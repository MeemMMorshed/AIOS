"""Inspect the installed SDK package version."""

import argparse

from aios_sdk import __version__


def main() -> None:
    parser = argparse.ArgumentParser(
        prog="aios-sdk",
        description="Phase 1 package foundation. Runtime client APIs are not implemented.",
        allow_abbrev=False,
    )
    parser.add_argument("--version", action="version", version=f"aios-runtime-sdk {__version__}")
    parser.parse_args()
    parser.print_help()


if __name__ == "__main__":
    main()
