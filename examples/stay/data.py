import csv
from statistics import median


def load(path="patients.csv"):
    with open(path, newline="") as f:
        rows = list(csv.DictReader(f))
    known = [float(r["age"]) for r in rows if r["age"]]
    middle = median(known)
    for r in rows:
        r["age"] = float(r["age"]) if r["age"] else middle
        r["severity"] = int(r["severity"])
        r["days"] = float(r["days"])
    return rows


def features(row):
    wards = [float(row["ward"] == w) for w in ("north", "south", "east")]
    return [row["age"], row["severity"], *wards]
