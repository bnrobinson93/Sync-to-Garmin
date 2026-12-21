# /// script
# requires-python = ">=3.12"
# dependencies = ["garminconnect>=0.3.19"]
# ///
"""Push weekly weigh-ins from the Obsidian vault to Garmin Connect."""

import datetime
import getpass
import os
import re
import sys
from pathlib import Path

from garminconnect import Garmin, GarminConnectAuthenticationError

VAULT = Path("~/Documents/Vault/Periodic/Weekly").expanduser()
TOKENS = "~/.garminconnect"
HEIGHT_IN = 74
LBS_PER_KG = 2.20462
MIN_LBS, MAX_LBS = 100, 400


def weigh_ins():
    for note in sorted(VAULT.glob("????-W??.md")):
        line = next((l for l in note.read_text().splitlines() if l.endswith("^weight")), "")
        match = re.match(r"\s*([\d.]+)\s*lbs,\s*([\d.]+)%", line)
        if not match:
            continue
        lbs, fat = map(float, match.groups())
        # Exit rather than skip: once a later week syncs, a skipped one is never retried.
        if not MIN_LBS <= lbs <= MAX_LBS or not 0 < fat < 100:
            sys.exit(f"implausible weigh-in, fix the note and rerun: {note}: {line.strip()}")
        year, week = map(int, note.stem.split("-W"))
        # Notes don't record the weigh-in day, so use Saturday morning.
        when = datetime.datetime.combine(
            datetime.date.fromisocalendar(year, week, 6),
            datetime.time(18) if "6pm" in line else datetime.time(9, 30),
        )
        yield when, lbs, fat


def prompt_mfa():
    return input("Garmin security code (check email): ")


def connect():
    client = Garmin(prompt_mfa=prompt_mfa)
    try:
        client.login(TOKENS)
    except GarminConnectAuthenticationError:
        client = Garmin(
            os.getenv("GARMIN_EMAIL") or input("Garmin email: "),
            os.getenv("GARMIN_PASSWORD") or getpass.getpass("Garmin password: "),
            prompt_mfa=prompt_mfa,
        )
        client.login(TOKENS)
        client.client.dump(str(Path(TOKENS).expanduser()))
    return client


def main():
    dry_run = "--dry-run" in sys.argv
    entries = list(weigh_ins())
    if not entries:
        sys.exit(f"no weigh-ins found in {VAULT}")

    client = connect()
    first, last = entries[0][0].date().isoformat(), datetime.date.today().isoformat()
    existing = client.get_body_composition(first, last).get("dateWeightList") or []
    latest = max((e["calendarDate"] for e in existing), default="")
    print(f"latest weigh-in on Garmin: {latest or 'none'}")

    for when, lbs, fat in entries:
        if when.date().isoformat() <= latest:
            continue
        print(f"{'would add' if dry_run else 'adding'} {when:%Y-%m-%d}: {lbs} lbs, {fat}%")
        if dry_run:
            continue
        client.add_body_composition(
            when.isoformat(),
            weight=lbs / LBS_PER_KG,
            percent_fat=fat,
            bmi=round(703 * lbs / HEIGHT_IN**2, 1),
        )


if __name__ == "__main__":
    main()
