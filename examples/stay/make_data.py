"""Makes patients.csv. The patients are invented, so that the example is free of
real ones, but the troubles are the usual kind: ages are missing, and a few
patients are far older than the rest."""
import csv
import random

rng = random.Random(13)
rows = []
for i in range(300):
    old = rng.random() < 0.06
    age = rng.gauss(96, 3) if old else max(rng.gauss(46, 11), 18)
    severity = rng.randint(1, 5)
    ward = rng.choice(["north", "south", "east"])
    days = 1.5 + 0.09 * age + 1.4 * severity + (1.2 if ward == "east" else 0) + rng.gauss(0, 1.3)
    if rng.random() < 0.03:
        days += rng.uniform(15, 30)  # waiting for a place in a home
    lost = rng.random() < 0.18
    rows.append([i, "" if lost else round(age), severity, ward, round(max(days, 1), 1)])

with open("patients.csv", "w", newline="") as f:
    out = csv.writer(f)
    out.writerow(["patient", "age", "severity", "ward", "days"])
    out.writerows(rows)
