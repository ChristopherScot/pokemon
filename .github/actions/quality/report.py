"""Build one service report from the files in its coverage profile."""

import json
import os
import re
import subprocess
import sys
from importlib.metadata import version
from pathlib import Path
from urllib.parse import quote

import lizard


def go_coverage(profile, module):
    # Each Go block has a statement count and an execution count.
    files = {}
    for block in profile.splitlines()[1:]:
        location, statements, hits = block.rsplit(" ", 2)
        path = Path(location.rsplit(":", 1)[0]).relative_to(module).as_posix()
        if path.startswith(("api/", "internal/dbgen/")):
            continue  # Generated OpenAPI and SQL code.
        counts = files.setdefault(path, {"covered": 0, "total": 0})
        counts["total"] += int(statements)
        if int(hits) > 0:
            counts["covered"] += int(statements)
    return files


def web_coverage(summary):
    files = {}
    for filename, metrics in summary.items():
        if filename == "total":
            continue
        path = Path(filename).resolve().relative_to(Path.cwd()).as_posix()
        lines = metrics["lines"]
        files[path] = {"covered": lines["covered"], "total": lines["total"]}
    return files


def functions(files):
    analyze = lizard.FileAnalyzer(lizard.get_extensions(["cognitive"]))
    for path in sorted(files):
        source = Path(path).read_text(encoding="utf-8")
        for fn in analyze.analyze_source_code(path, source).function_list:
            yield {
                "file": path,
                "line": fn.start_line,
                "name": fn.name,
                "cyclomatic": fn.cyclomatic_complexity,
                "cognitive": fn.cognitive_complexity,
                "code_lines": fn.nloc,
            }


def measure(work):
    if Path("go.mod").is_file():
        module = subprocess.check_output(["go", "list", "-m"], text=True).strip()
        files = go_coverage((work / "coverage.out").read_text(), module)
        unit = "statements"
    else:
        files = web_coverage(json.loads((work / "coverage-summary.json").read_text()))
        unit = "lines"
    total = sum(f["total"] for f in files.values())
    covered = sum(f["covered"] for f in files.values())
    rows = list(functions(files))
    if not total or not rows:
        raise ValueError("Expected coverage and function metrics for this service")
    root = subprocess.check_output(
        ["git", "rev-parse", "--show-toplevel"], text=True
    ).strip()
    app = Path.cwd().relative_to(Path(root).resolve()).as_posix()
    if not re.fullmatch(r"[A-Za-z0-9._/@ ()-]+", app) or len(quote(app, safe="")) > 240:
        raise ValueError("Unsupported application path for the quality dashboard")
    return {
        "schema_version": 1,
        "analyzer": "lizard-" + version("lizard"),
        "app_path": app,
        "service": os.getenv("QUALITY_SERVICE") or Path.cwd().name,
        "revision": subprocess.check_output(
            ["git", "rev-parse", "HEAD"], text=True
        ).strip(),
        "run_id": os.getenv("GITHUB_RUN_ID"),
        "run_attempt": os.getenv("GITHUB_RUN_ATTEMPT"),
        "coverage": {
            "unit": unit,
            "covered": covered,
            "total": total,
            "percent": round(100 * covered / total, 2),
        },
        "max_cyclomatic": max(f["cyclomatic"] for f in rows),
        "max_cognitive": max(f["cognitive"] for f in rows),
        "functions_over_50_code_lines": sum(f["code_lines"] > 50 for f in rows),
        "files": files,
        "functions": rows,
    }


def summary(report):
    cov = report["coverage"]
    rows = report["functions"]
    lines = [
        f"## {report['service']} quality · `{report['revision'][:12]}`",
        "",
        "Metric | Result",
        "--- | ---:",
        f"Test coverage | {cov['percent']:.2f}% ({cov['covered']}/{cov['total']} {cov['unit']})",
        f"Peak cyclomatic complexity | {report['max_cyclomatic']}",
        f"Peak cognitive complexity | {report['max_cognitive']}",
        f"Functions over 50 code lines | {report['functions_over_50_code_lines']}/{len(rows)}",
        "",
        "### Highest cyclomatic complexity",
        "",
        "Function | Location | Cyclomatic | Cognitive | Code lines",
        "--- | --- | ---: | ---: | ---:",
    ]
    for fn in sorted(rows, key=lambda f: -f["cyclomatic"])[:5]:
        name = fn["name"].replace("`", "'").replace("|", r"\|")
        lines.append(
            f"`{name}` | `{fn['file']}:{fn['line']}` | "
            f"{fn['cyclomatic']} | {fn['cognitive']} | {fn['code_lines']}"
        )
    return "\n".join(lines) + "\n"


if __name__ == "__main__":
    report = measure(Path(sys.argv[1]))
    out = Path(sys.argv[2])
    out.mkdir()
    (out / "metrics.json").write_text(json.dumps(report, indent=2) + "\n")
    (out / "summary.md").write_text(summary(report))
