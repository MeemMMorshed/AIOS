"""Inspect the installed SDK package version."""

import argparse

from aios_sdk import __version__


def main() -> None:
    parser = argparse.ArgumentParser(
        prog="aios-sdk",
        description="AIOS SDK metadata. Use aios_sdk.client.Client for runtime control.",
        allow_abbrev=False,
    )
    parser.add_argument("--version", action="version", version=f"aios-runtime-sdk {__version__}")
    parser.parse_args()
    parser.print_help()


if __name__ == "__main__":
    main()
