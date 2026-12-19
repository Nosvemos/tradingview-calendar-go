"""Build hooks for the tradingview-calendar-go Python package.

The package ships the Go shared library (libtvcalendar.so / .dylib / .dll) and
loads it with ctypes. Building a wheel compiles that library from the Go
sources in the parent directory, so the Go toolchain and a C compiler (cgo)
must be available. All metadata lives in pyproject.toml.
"""

import os
import platform
import shutil
import subprocess

from setuptools import setup
from setuptools.command.build_py import build_py
from setuptools.dist import Distribution

try:
    from setuptools.command.bdist_wheel import bdist_wheel
except ImportError:  # setuptools < 70.1
    from wheel.bdist_wheel import bdist_wheel

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(HERE)
PACKAGE = "tradingview_calendar"


def library_name():
    system = platform.system().lower()
    if system == "windows":
        return "libtvcalendar.dll"
    if system == "darwin":
        return "libtvcalendar.dylib"
    return "libtvcalendar.so"


class BuildGoLibrary(build_py):
    """Compiles the Go c-shared library and places it inside the package."""

    def run(self):
        super().run()
        target_dir = os.path.abspath(os.path.join(self.build_lib, PACKAGE))
        os.makedirs(target_dir, exist_ok=True)
        target = os.path.join(target_dir, library_name())

        prebuilt = os.path.join(HERE, PACKAGE, library_name())
        if os.path.exists(prebuilt):
            shutil.copyfile(prebuilt, target)
            return

        if not os.path.isdir(os.path.join(REPO_ROOT, "pkg", "bindings")):
            raise RuntimeError(
                "Go sources not found. Build wheels from a checkout of "
                "https://github.com/Nosvemos/tradingview-calendar-go"
            )

        env = dict(os.environ, CGO_ENABLED="1")
        cmd = [
            "go", "build", "-trimpath", "-ldflags=-s -w",
            "-buildmode=c-shared", "-o", target, "./pkg/bindings",
        ]
        print("Building Go shared library:", " ".join(cmd))
        subprocess.check_call(cmd, cwd=REPO_ROOT, env=env)

        # cgo also writes a C header next to the library; the wheel does not need it.
        header = os.path.splitext(target)[0] + ".h"
        if os.path.exists(header):
            os.unlink(header)


class BinaryDistribution(Distribution):
    """Marks the distribution as platform specific."""

    def has_ext_modules(self):
        return True


class PlatformWheel(bdist_wheel):
    """The library is loaded via ctypes, so one wheel per platform serves every Python 3."""

    def finalize_options(self):
        super().finalize_options()
        self.root_is_pure = False

    def get_tag(self):
        _, _, plat = super().get_tag()
        return "py3", "none", plat


setup(
    version=os.environ.get("TVCAL_VERSION", "0.0.0.dev0"),
    distclass=BinaryDistribution,
    cmdclass={"build_py": BuildGoLibrary, "bdist_wheel": PlatformWheel},
)
