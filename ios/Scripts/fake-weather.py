"""Writes the fixed answers of the fake Open-Meteo (served by the fake Jellyfin
container): a forecast of three days from today, so the days after it are
"usual weather", and five full years of archive.

Usage: python3 -I fake-weather.py <output folder>
"""
import datetime
import json
import sys
from pathlib import Path

folder = Path(sys.argv[1])
folder.mkdir(parents=True, exist_ok=True)
today = datetime.date.today()

forecast = {
    "time": [(today + datetime.timedelta(days=i)).isoformat() for i in range(3)],
    "weather_code": [0, 61, 3],
    "temperature_2m_max": [14, 12, 10],
    "temperature_2m_min": [5, 6, 6],
    "precipitation_probability_max": [0, 80, 20],
}

first = datetime.date(today.year - 6, 1, 1)
days = (datetime.date(today.year - 1, 12, 31) - first).days + 1
archive = {
    "time": [(first + datetime.timedelta(days=i)).isoformat() for i in range(days)],
    "temperature_2m_max": [13] * days,
    "temperature_2m_min": [3] * days,
    # Rain one day out of three.
    "precipitation_sum": [2 if i % 3 == 0 else 0 for i in range(days)],
}

for name, daily in (("forecast", forecast), ("archive", archive)):
    (folder / f"{name}.json").write_text(json.dumps({"daily": daily}))
