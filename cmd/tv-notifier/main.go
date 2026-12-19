package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Nosvemos/tradingview-calendar-go/pkg/tvcalendar"
	"github.com/spf13/cobra"
)

var (
	discordWebhookFlag  string
	slackWebhookFlag    string
	genericWebhookFlag  string
	telegramTokenFlag   string
	telegramChatFlag    string
	pollingIntervalFlag time.Duration
	leadTimeFlag        time.Duration
	minImpactFlag       string

	notifiedCache = make(map[string]time.Time)
	cacheMu       sync.Mutex
)

var rootCmd = &cobra.Command{
	Use:   "tv-notifier",
	Short: "tv-notifier: Real-time Discord/Slack/Telegram Economic News Alert Daemon",
	Long: `tv-notifier is an economic calendar alert daemon that polls 
the live economic feed and dispatches rich card alerts to Discord, Slack, Telegram, and generic webhooks 
before high-impact macroeconomic news releases.`,
	SilenceUsage: true,
	Run: func(cmd *cobra.Command, args []string) {
		executeNotifier()
	},
}

// Build metadata, injected by GoReleaser.
var version = "dev"

func init() {
	rootCmd.Flags().StringVar(&discordWebhookFlag, "discord-webhook", "", "Discord Webhook URL for rich channel alerts")
	rootCmd.Flags().StringVar(&slackWebhookFlag, "slack-webhook", "", "Slack Incoming Webhook URL for channel alerts")
	rootCmd.Flags().StringVar(&genericWebhookFlag, "generic-webhook", "", "Generic HTTP POST Webhook URL for custom alert ingestion")
	rootCmd.Flags().StringVar(&telegramTokenFlag, "telegram-token", "", "Telegram Bot API Token")
	rootCmd.Flags().StringVar(&telegramChatFlag, "telegram-chat", "", "Telegram Channel or Group Chat ID")
	rootCmd.Flags().DurationVarP(&pollingIntervalFlag, "interval", "i", 60*time.Second, "Polling interval to check for calendar updates")
	rootCmd.Flags().DurationVarP(&leadTimeFlag, "lead-time", "l", 15*time.Minute, "Lead time to send alert before the event release")
	rootCmd.Flags().StringVar(&minImpactFlag, "min-impact", "High", "Minimum impact level to alert (High, Medium, Low)")
}

func main() {
	log.SetFlags(log.LstdFlags)
	rootCmd.Version = version
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// validateEndpointsConfigured checks if at least one alerting channel is set.
func validateEndpointsConfigured() bool {
	return discordWebhookFlag != "" || (telegramTokenFlag != "" && telegramChatFlag != "") || slackWebhookFlag != "" || genericWebhookFlag != ""
}

func executeNotifier() {
	if pollingIntervalFlag <= 0 {
		log.Fatalf("Error: --interval must be greater than zero")
	}
	if !validateEndpointsConfigured() {
		log.Fatalf("Error: You must configure at least one notification endpoint (--discord-webhook, --telegram-token/chat, --slack-webhook, or --generic-webhook)")
	}

	minImpact := tvcalendar.ImpactHigh
	switch strings.ToLower(minImpactFlag) {
	case "medium":
		minImpact = tvcalendar.ImpactMedium
	case "low":
		minImpact = tvcalendar.ImpactLow
	}

	fmt.Println("\033[1;36m================================================================================\033[0m")
	fmt.Println("\033[1;35m  TRADINGVIEW CALENDAR REAL-TIME NEWS ALERTS DAEMON STARTED  \033[0m")
	fmt.Printf("  • Polling Interval : %v\n", pollingIntervalFlag)
	fmt.Printf("  • Notification Lead: %v\n", leadTimeFlag)
	fmt.Printf("  • Minimum Impact   : %s\n", minImpactFlag)
	if discordWebhookFlag != "" {
		fmt.Println("  • Discord Webhook  : Configured ✅")
	}
	if telegramTokenFlag != "" && telegramChatFlag != "" {
		fmt.Println("  • Telegram Bot     : Configured ✅")
	}
	if slackWebhookFlag != "" {
		fmt.Println("  • Slack Webhook    : Configured ✅")
	}
	if genericWebhookFlag != "" {
		fmt.Println("  • Generic Webhook  : Configured ✅")
	}
	fmt.Println("\033[1;36m================================================================================\033[0m")
	fmt.Println("Listening for upcoming high-volatility events... Press Ctrl+C to terminate.")

	client := tvcalendar.NewClient(
		tvcalendar.WithTimeLocation(time.UTC),
	)
	defer client.Close()

	loadNotifiedCache()
	go runCacheCleaner()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	ticker := time.NewTicker(pollingIntervalFlag)
	defer ticker.Stop()

	checkAndAlert(client, minImpact)

	for {
		select {
		case <-sigChan:
			fmt.Println("\nGracefully shutting down alert daemon...")
			return
		case <-ticker.C:
			checkAndAlert(client, minImpact)
		}
	}
}

func checkAndAlert(client *tvcalendar.Client, minImpact tvcalendar.Impact) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	events, err := client.FetchLiveFeed(ctx)
	if err != nil {
		log.Printf("Error pulling live feed: %v\n", err)
		return
	}

	now := time.Now().UTC()
	alertThreshold := now.Add(leadTimeFlag)

	for _, e := range events {
		if !isImpactAllowed(e.Impact, minImpact) {
			continue
		}
		if e.IsAllDay || e.IsTentative {
			continue
		}

		releaseTime := e.Date.UTC()
		cacheKey := fmt.Sprintf("%d-%s-%s", releaseTime.Unix(), e.Currency, strings.ToLower(e.Title))

		cacheMu.Lock()
		_, alreadyNotified := notifiedCache[cacheKey]
		cacheMu.Unlock()

		if alreadyNotified {
			continue
		}

		if (releaseTime.After(now) || releaseTime.Equal(now)) && (releaseTime.Before(alertThreshold) || releaseTime.Equal(alertThreshold)) {
			minutesRemaining := int(releaseTime.Sub(now).Minutes())
			fmt.Printf("[%s] Upcoming Event Alert in %d minutes: %s | %s | %s\n",
				time.Now().Format("15:04:05"), minutesRemaining, e.Currency, string(e.Impact), e.Title)

			dispatchAlerts(e, minutesRemaining)

			cacheMu.Lock()
			notifiedCache[cacheKey] = releaseTime
			cacheMu.Unlock()

			saveNotifiedCache()
		}
	}
}

// dispatchAlerts sends the alert to every configured channel in parallel and logs failures.
func dispatchAlerts(e tvcalendar.Event, minutesLeft int) {
	type channel struct {
		name string
		send func(tvcalendar.Event, int) error
	}
	var channels []channel
	if discordWebhookFlag != "" {
		channels = append(channels, channel{"discord", sendDiscordAlert})
	}
	if slackWebhookFlag != "" {
		channels = append(channels, channel{"slack", sendSlackAlert})
	}
	if genericWebhookFlag != "" {
		channels = append(channels, channel{"webhook", sendGenericWebhookAlert})
	}
	if telegramTokenFlag != "" && telegramChatFlag != "" {
		channels = append(channels, channel{"telegram", sendTelegramAlert})
	}

	var wg sync.WaitGroup
	for _, ch := range channels {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ch.send(e, minutesLeft); err != nil {
				log.Printf("Failed to deliver %s alert for %q: %v", ch.name, e.Title, err)
			}
		}()
	}
	wg.Wait()
}

func isImpactAllowed(imp tvcalendar.Impact, min tvcalendar.Impact) bool {
	weight := func(i tvcalendar.Impact) int {
		switch i {
		case tvcalendar.ImpactHigh:
			return 3
		case tvcalendar.ImpactMedium:
			return 2
		case tvcalendar.ImpactLow:
			return 1
		default:
			return 0
		}
	}
	return weight(imp) >= weight(min)
}

// cleanCache prunes entries older than 1 hour from memory.
func cleanCache(now time.Time) bool {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	changed := false
	for key, releaseTime := range notifiedCache {
		if now.Sub(releaseTime) > 1*time.Hour {
			delete(notifiedCache, key)
			changed = true
		}
	}
	return changed
}

func runCacheCleaner() {
	ticker := time.NewTicker(2 * time.Hour)
	for range ticker.C {
		if cleanCache(time.Now().UTC()) {
			saveNotifiedCache()
		}
	}
}

func getNotifierCacheFilePath() string {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	dir := filepath.Join(cacheDir, "tradingview-calendar-go")
	_ = os.MkdirAll(dir, 0700)
	return filepath.Join(dir, "notified_cache.json")
}

func loadNotifiedCache() {
	path := getNotifierCacheFilePath()
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}

	cacheMu.Lock()
	defer cacheMu.Unlock()

	var tempMap map[string]string
	if err := json.Unmarshal(data, &tempMap); err != nil {
		return
	}

	for k, v := range tempMap {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			notifiedCache[k] = t
		}
	}
}

func saveNotifiedCache() {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	tempMap := make(map[string]string)
	for k, v := range notifiedCache {
		tempMap[k] = v.Format(time.RFC3339)
	}

	data, err := json.Marshal(tempMap)
	if err != nil {
		return
	}

	path := getNotifierCacheFilePath()
	_ = os.WriteFile(path, data, 0600)
}

var webhookHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
}

func sendDiscordAlert(e tvcalendar.Event, minutesLeft int) error {
	color := 9807270 // Gray
	emoji := "⚪"
	switch e.Impact {
	case tvcalendar.ImpactHigh:
		color = 15158332 // Red
		emoji = "🔴"
	case tvcalendar.ImpactMedium:
		color = 15105570 // Orange
		emoji = "🟡"
	case tvcalendar.ImpactLow:
		color = 3066993 // Green
		emoji = "🟢"
	}

	timeFormatted := e.Date.UTC().Format("15:04 UTC")

	payload := map[string]interface{}{
		"embeds": []map[string]interface{}{
			{
				"title":       fmt.Sprintf("%s Economic Event Warning", emoji),
				"description": fmt.Sprintf("**%s** is releasing in **%d minutes**!", e.Title, minutesLeft),
				"color":       color,
				"fields": []map[string]interface{}{
					{"name": "Currency", "value": e.Currency, "inline": true},
					{"name": "Volatility threat", "value": string(e.Impact), "inline": true},
					{"name": "Scheduled Time", "value": timeFormatted, "inline": true},
					{"name": "Consensus forecast", "value": getValOrDash(e.Forecast), "inline": true},
					{"name": "Previous value", "value": getValOrDash(e.Previous), "inline": true},
				},
				"footer": map[string]string{
					"text": "tradingview-calendar-go • Alerts",
				},
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := webhookHTTPClient.Post(discordWebhookFlag, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("bad status response from discord: %s", resp.Status)
	}

	return nil
}

func sendTelegramAlert(e tvcalendar.Event, minutesLeft int) error {
	emoji := "⚪"
	switch e.Impact {
	case tvcalendar.ImpactHigh:
		emoji = "🔴"
	case tvcalendar.ImpactMedium:
		emoji = "🟡"
	case tvcalendar.ImpactLow:
		emoji = "🟢"
	}

	message := fmt.Sprintf(
		"%s *ECONOMIC EVENT WARNING*\n\n"+
			"*Event:* %s\n"+
			"*Releasing in:* %d minutes\n\n"+
			"• *Currency:* %s\n"+
			"• *Scheduled Time:* %s\n"+
			"• *Impact Level:* %s\n"+
			"• *Analyst Forecast:* %s\n"+
			"• *Previous Value:* %s\n\n"+
			"_Powered by tradingview-calendar-go_",
		emoji,
		escapeMarkdown(e.Title),
		minutesLeft,
		escapeMarkdown(e.Currency),
		escapeMarkdown(e.Date.UTC().Format("15:04 UTC")),
		escapeMarkdown(string(e.Impact)),
		escapeMarkdown(getValOrDash(e.Forecast)),
		escapeMarkdown(getValOrDash(e.Previous)),
	)

	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", telegramTokenFlag)
	formData := url.Values{
		"chat_id":    {telegramChatFlag},
		"text":       {message},
		"parse_mode": {"Markdown"},
	}

	resp, err := webhookHTTPClient.PostForm(apiURL, formData)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bad status response from telegram: %s", resp.Status)
	}

	return nil
}

func sendSlackAlert(e tvcalendar.Event, minutesLeft int) error {
	emoji := ":white_circle:"
	switch e.Impact {
	case tvcalendar.ImpactHigh:
		emoji = ":red_circle:"
	case tvcalendar.ImpactMedium:
		emoji = ":large_orange_circle:"
	case tvcalendar.ImpactLow:
		emoji = ":large_green_circle:"
	}

	payload := map[string]interface{}{
		"blocks": []map[string]interface{}{
			{
				"type": "header",
				"text": map[string]string{
					"type": "plain_text",
					"text": fmt.Sprintf("%s Economic Event Warning", emoji),
				},
			},
			{
				"type": "section",
				"text": map[string]string{
					"type": "mrkdwn",
					"text": fmt.Sprintf("*%s* is releasing in *%d minutes*!", e.Title, minutesLeft),
				},
			},
			{
				"type": "section",
				"fields": []map[string]string{
					{"type": "mrkdwn", "text": fmt.Sprintf("*Currency:*\n%s", e.Currency)},
					{"type": "mrkdwn", "text": fmt.Sprintf("*Impact:*\n%s", string(e.Impact))},
					{"type": "mrkdwn", "text": fmt.Sprintf("*Scheduled Time:*\n%s", e.Date.UTC().Format("15:04 UTC"))},
					{"type": "mrkdwn", "text": fmt.Sprintf("*Forecast:*\n%s", getValOrDash(e.Forecast))},
					{"type": "mrkdwn", "text": fmt.Sprintf("*Previous:*\n%s", getValOrDash(e.Previous))},
				},
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := webhookHTTPClient.Post(slackWebhookFlag, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("bad status response from slack: %s", resp.Status)
	}

	return nil
}

func sendGenericWebhookAlert(e tvcalendar.Event, minutesLeft int) error {
	payload := map[string]interface{}{
		"event":        e,
		"minutes_left": minutesLeft,
		"timestamp":    time.Now().UTC().Unix(),
		"source":       "tradingview-calendar-go",
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := webhookHTTPClient.Post(genericWebhookFlag, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("bad status response from generic webhook: %s", resp.Status)
	}

	return nil
}

func getValOrDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

func escapeMarkdown(text string) string {
	replacer := strings.NewReplacer(
		"_", "\\_",
		"*", "\\*",
		"[", "\\[",
		"`", "\\`",
	)
	return replacer.Replace(text)
}
