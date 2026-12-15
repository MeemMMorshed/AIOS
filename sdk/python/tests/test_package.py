"""Check the installed distribution, not a sys.path-injected source tree."""

import subprocess
import sys
from importlib import metadata, resources

import aios_sdk


def test_distribution_metadata_and_typing_marker() -> None:
    assert aios_sdk.__version__ == metadata.version("aios-runtime-sdk")
    assert resources.files("aios_sdk").joinpath("py.typed").is_file()


def test_module_entry_point() -> None:
    result = subprocess.run(
        [sys.executable, "-m", "aios_sdk", "--version"],
        check=True,
        capture_output=True,
        text=True,
    )
    assert result.stdout.strip() == f"aios-runtime-sdk {aios_sdk.__version__}"
    assert not result.stderr


def test_module_rejects_unimplemented_commands() -> None:
    result = subprocess.run(
        [sys.executable, "-m", "aios_sdk", "submit"],
        check=False,
        capture_output=True,
        text=True,
    )
    assert result.returncode == 2
    assert "unrecognized arguments" in result.stderr
