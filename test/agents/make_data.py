"""Makes readings.csv: hourly temperatures of six stations over ten weeks. The
trouble in it is the usual kind, and nothing tells the agent about it."""
import csv
import math
import random
import sys

rng = random.Random(4)
rows = []
weather = 0.0
base = {"harbour": 11, "mill": 9.5, "bridge": 10, "school": 12, "hill": 7, "field": 9}
day_weather = []
for d in range(70):
    weather = 0.75 * weather + rng.gauss(0, 1.9)
    day_weather.append(weather)
for name, mean in base.items():
    stuck = None
    for h in range(70 * 24):
        day, hour = divmod(h, 24)
        t = mean + 0.09 * day + day_weather[day] + 4 * math.sin((hour - 9) / 24 * 2 * math.pi) + rng.gauss(0, 0.5)
        if name == "bridge" and 40 * 24 <= h < 45 * 24:  # frozen sensor
            stuck = stuck if stuck is not None else round(t, 1)
            t = stuck
        if name == "hill" and day >= 30:  # new device, other unit
            t = t * 9 / 5 + 32
        if rng.random() < 0.01 or (name == "field" and hour < 6 and rng.random() < 0.5):
            continue  # the field station runs out of battery at night
        if rng.random() < 0.002:
            t = -99.9
        rows.append([day, hour, name, f"{t:.1f}"])

rows.sort(key=lambda r: (r[0], r[1], r[2]))
with open(sys.argv[1], "w", newline="") as f:
    out = csv.writer(f)
    out.writerow(["day", "hour", "station", "temperature"])
    out.writerows(rows)
