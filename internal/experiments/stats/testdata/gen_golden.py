"""Writes golden.json: GrowthBook's gbstats 0.8.0 answering the same cases the Go port runs.

Run once when the cases change (gbstats 0.8.0 pins an old pandas, so install it without deps):
    uv venv --python 3.12 /tmp/gb && uv pip install --python /tmp/gb/bin/python --no-deps gbstats==0.8.0
    uv pip install --python /tmp/gb/bin/python numpy scipy pandas pydantic packaging
    /tmp/gb/bin/python -I internal/experiments/stats/testdata/gen_golden.py
"""
import json, os
import numpy as np
from scipy.stats import t as tdist, chi2
from gbstats.models.statistics import SampleMeanStatistic, ProportionStatistic, RatioStatistic, RegressionAdjustedStatistic
from gbstats.frequentist.tests import TwoSidedTTest, SequentialTwoSidedTTest, FrequentistConfig, SequentialConfig
from gbstats.utils import check_srm

rng = np.random.default_rng(20261128)
out = {"compare": [], "srm": [], "t": [], "chi2": []}

def mean_stat(x):
    return {"type": "mean", "n": int(len(x)), "sum": float(x.sum()), "sum_squares": float((x * x).sum())}

def prop_stat(x):
    return {"type": "proportion", "n": int(len(x)), "sum": float(x.sum())}

def build(s):
    if s["type"] == "mean":
        return SampleMeanStatistic(n=s["n"], sum=s["sum"], sum_squares=s["sum_squares"])
    if s["type"] == "proportion":
        return ProportionStatistic(n=s["n"], sum=s["sum"])
    if s["type"] == "ratio":
        return RatioStatistic(n=s["n"], m_statistic=build(s["m"]), d_statistic=build(s["d"]), m_d_sum_of_products=s["sum_of_products"])
    if s["type"] == "cuped":
        return RegressionAdjustedStatistic(n=s["n"], post_statistic=build(s["post"]), pre_statistic=build(s["pre"]), post_pre_sum_of_products=s["sum_of_products"], theta=0)

def sample(kind, n, lift):
    if kind == "proportion":
        return prop_stat((rng.random(n) < rng.uniform(0.02, 0.4) * (1 + lift)).astype(float))
    if kind == "mean":
        return mean_stat(rng.lognormal(2, 1, n) * (1 + lift))
    if kind == "ratio":
        d = rng.poisson(3, n).astype(float) + 1
        m = d * rng.lognormal(3, 0.6, n) * (1 + lift)
        return {"type": "ratio", "n": n, "m": mean_stat(m), "d": mean_stat(d), "sum_of_products": float((m * d).sum())}
    if kind in ("cuped", "cuped_prop"):
        if kind == "cuped":
            pre = rng.lognormal(2, 1, n)
            post = pre * rng.uniform(0.6, 1.4, n) * (1 + lift) + rng.normal(0, 2, n)
            P, Q = mean_stat(post), mean_stat(pre)
        else:
            pre = (rng.random(n) < 0.3).astype(float)
            post = np.where(rng.random(n) < 0.7, pre, (rng.random(n) < 0.3 * (1 + lift)).astype(float))
            P, Q = prop_stat(post), prop_stat(pre)
        return {"type": "cuped", "n": n, "post": P, "pre": Q, "sum_of_products": float((post * pre).sum())}

for i in range(240):
    kind = ["proportion", "mean", "ratio", "cuped", "cuped_prop"][i % 5]
    na, nb = int(rng.integers(60, 6000)), int(rng.integers(60, 6000))
    a, b = sample(kind, na, 0), sample(kind, nb, float(rng.choice([0, 0.02, 0.1, -0.05])))
    cfg = {"alpha": float(rng.choice([0.05, 0.1, 0.01])), "relative": bool(i % 3 != 0), "sequential": bool(i % 2 == 0), "tuning": float(rng.choice([5000, 1000]))}
    dt = "relative" if cfg["relative"] else "absolute"
    if cfg["sequential"]:
        r = SequentialTwoSidedTTest(build(a), build(b), SequentialConfig(alpha=cfg["alpha"], difference_type=dt, sequential_tuning_parameter=cfg["tuning"])).compute_result()
    else:
        r = TwoSidedTTest(build(a), build(b), FrequentistConfig(alpha=cfg["alpha"], difference_type=dt)).compute_result()
    out["compare"].append({"a": a, "b": b, "config": cfg, "want": {"expected": r.expected, "ci": r.ci, "p_value": r.p_value, "stddev": r.uplift.stddev, "error": r.error_message or ""}})

# edge cases: a zero baseline, no variance, CUPED with no variance before (falls back to plain)
edges = [
    ({"type": "proportion", "n": 100, "sum": 0}, {"type": "proportion", "n": 100, "sum": 5}),
    ({"type": "mean", "n": 50, "sum": 100, "sum_squares": 200}, {"type": "mean", "n": 50, "sum": 120, "sum_squares": 400}),
    ({"type": "cuped", "n": 200, "post": {"type": "mean", "n": 200, "sum": 900, "sum_squares": 6000}, "pre": {"type": "mean", "n": 200, "sum": 200, "sum_squares": 200}, "sum_of_products": 900},
     {"type": "cuped", "n": 210, "post": {"type": "mean", "n": 210, "sum": 1000, "sum_squares": 7000}, "pre": {"type": "mean", "n": 210, "sum": 210, "sum_squares": 210}, "sum_of_products": 1000}),
]
for a, b in edges:
    for seq in (True, False):
        cfg = {"alpha": 0.05, "relative": True, "sequential": seq, "tuning": 5000}
        T = SequentialTwoSidedTTest(build(a), build(b), SequentialConfig()) if seq else TwoSidedTTest(build(a), build(b), FrequentistConfig())
        r = T.compute_result()
        out["compare"].append({"a": a, "b": b, "config": cfg, "want": {"expected": r.expected, "ci": r.ci, "p_value": r.p_value, "stddev": r.uplift.stddev, "error": r.error_message or ""}})

for i in range(60):
    k = int(rng.integers(2, 5))
    w = list(rng.dirichlet(np.ones(k)))
    users = [int(x) for x in rng.multinomial(int(rng.integers(0, 20000)), w)]
    if i % 4 == 0:
        users[0] = int(users[0] * 1.05)
    out["srm"].append({"users": users, "weights": [float(x) for x in w], "want": float(check_srm(users, w))})

for dof in [1, 2, 3.5, 7, 12.25, 30, 99, 1000, 54321.5]:
    for x in [-6, -2.5, -1, -0.1, 0, 0.3, 1.96, 3, 8]:
        out["t"].append({"x": x, "dof": dof, "cdf": float(tdist.cdf(x, dof))})
    for p in [0.9, 0.95, 0.975, 0.995, 0.9995]:
        out["t"].append({"p": p, "dof": dof, "ppf": float(tdist.ppf(p, dof))})
for k in [1, 2, 3, 5, 10]:
    for x in [0, 0.1, 1, 3.84, 10, 25, 60]:
        out["chi2"].append({"x": x, "k": k, "sf": float(chi2.sf(x, k))})

path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "golden.json")
with open(path, "w") as f:
    json.dump(out, f, indent=1)
print(len(out["compare"]), "comparisons,", len(out["srm"]), "srm,", len(out["t"]), "t,", len(out["chi2"]), "chi2")
