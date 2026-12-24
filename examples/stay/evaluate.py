import random
from statistics import mean

from data import load
from models import Ridge, WardMean

SEED = 3
FOLDS = 5


def folds(rows):
    rows = rows[:]
    random.Random(SEED).shuffle(rows)
    return [rows[i::FOLDS] for i in range(FOLDS)]


def error(model, rows):
    parts = folds(rows)
    errors = []
    for i, test in enumerate(parts):
        train = [r for k, p in enumerate(parts) if k != i for r in p]
        fitted = model.fit(train)
        errors.append(mean(abs(fitted.predict(r) - r["days"]) for r in test))
    return mean(errors)


if __name__ == "__main__":
    rows = load()
    for name, model in [("ward mean", WardMean()), ("ridge", Ridge())]:
        print(f"{name:10s} {error(model, rows):.2f} days off")
