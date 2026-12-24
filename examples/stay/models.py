from collections import defaultdict
from statistics import mean

from data import features


class WardMean:
    """The baseline: every patient stays as long as their ward's average."""

    def fit(self, rows):
        days = defaultdict(list)
        for r in rows:
            days[r["ward"], r["severity"] > 3].append(r["days"])
        self.days = {k: mean(v) for k, v in days.items()}
        self.all = mean(r["days"] for r in rows)
        return self

    def predict(self, row):
        return self.days.get((row["ward"], row["severity"] > 3), self.all)


class Ridge:
    """Linear regression with a penalty on large weights."""

    def __init__(self, penalty=1.0):
        self.penalty = penalty

    def fit(self, rows):
        xs = [features(r) for r in rows]
        self.shift = [mean(c) for c in zip(*xs)]
        xs = [[v - s for v, s in zip(x, self.shift)] for x in xs]
        self.base = mean(r["days"] for r in rows)
        ys = [r["days"] - self.base for r in rows]
        n = len(self.shift)
        a = [[sum(x[i] * x[j] for x in xs) + (i == j) * self.penalty for j in range(n)] for i in range(n)]
        b = [sum(x[i] * y for x, y in zip(xs, ys)) for i in range(n)]
        self.weights = solve(a, b)
        return self

    def predict(self, row):
        return self.base + sum(w * (v - s) for w, v, s in zip(self.weights, features(row), self.shift))


def solve(a, b):
    """Gauss elimination; a is symmetric and positive, so no pivoting."""
    n = len(b)
    a = [row[:] + [y] for row, y in zip(a, b)]
    for i in range(n):
        for j in range(i + 1, n):
            f = a[j][i] / a[i][i]
            a[j] = [v - f * w for v, w in zip(a[j], a[i])]
    x = [0.0] * n
    for i in reversed(range(n)):
        x[i] = (a[i][n] - sum(a[i][j] * x[j] for j in range(i + 1, n))) / a[i][i]
    return x
