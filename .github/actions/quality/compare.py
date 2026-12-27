"""Show a PR's quality measurements beside the last comparable base report."""

import io
import json
import os
import subprocess
import sys
import time
import zipfile
from pathlib import Path

LOOKUP_ERRORS = (
    KeyError,
    TypeError,
    ValueError,
    OSError,
    zipfile.BadZipFile,
    subprocess.SubprocessError,
)


def api(endpoint):
    return subprocess.check_output(["gh", "api", endpoint], timeout=10)


def candidates(actions, service, base, request):
    prefix = f"quality-{service}-"
    latest = {}
    for page in range(1, 11):
        try:
            batch = json.loads(request(f"{actions}/artifacts?per_page=100&page={page}"))
        except LOOKUP_ERRORS:
            if not latest:
                raise
            break
        for item in batch["artifacts"]:
            run = item.get("workflow_run") or {}
            if (
                not item["name"].startswith(prefix)
                or not item["name"][len(prefix) :].isdigit()
                or run.get("head_branch") != base["ref"]
                or run.get("head_repository_id") != base["repo"]["id"]
                or run.get("repository_id") != base["repo"]["id"]
            ):
                continue
            attempt = int(item["name"][len(prefix) :])
            if run["id"] not in latest or latest[run["id"]][0] < attempt:
                latest[run["id"]] = attempt, item
        if page * 100 >= batch["total_count"]:
            break
    return sorted(
        latest.values(), key=lambda pair: pair[1]["workflow_run"]["id"], reverse=True
    )


def comparable(actions, report, item, attempt, request):
    run = item["workflow_run"]
    job = json.loads(request(f"{actions}/runs/{run['id']}"))
    if (
        job["event"] != "push"
        or job["status"] != "completed"
        or job["conclusion"] != "success"
        or job["head_sha"] != run["head_sha"]
        or job["head_branch"] != run["head_branch"]
        or attempt > job["run_attempt"]
    ):
        return None
    data = request(f"{actions}/artifacts/{item['id']}/zip")
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        if (
            archive.namelist().count("metrics.json") != 1
            or archive.getinfo("metrics.json").file_size > 24 * 1024 * 1024
        ):
            return None
        before = json.loads(archive.read("metrics.json"))
    if (
        before["revision"] == run["head_sha"]
        and before["run_id"] == str(run["id"])
        and before["run_attempt"] == str(attempt)
        and before["service"] == report["service"]
        and before.get("app_path", "services/" + before["service"])
        == report["app_path"]
        and before.get("schema_version", 1) == report["schema_version"]
        and before.get("analyzer", "lizard-1.26.2") == report["analyzer"]
        and before["coverage"]["unit"] == report["coverage"]["unit"]
    ):
        return before
    return None


def ancestors(repo, start, request):
    """Walk the base branch's first parents in batches, starting at the PR base."""
    sha = start
    yield sha
    for _ in range(5):
        commits = json.loads(request(f"repos/{repo}/commits?sha={sha}&per_page=100"))
        parents = {item["sha"]: item["parents"] for item in commits}
        if sha not in parents:
            return
        while sha in parents:
            if not parents[sha]:
                return
            sha = parents.pop(sha)[0]["sha"]
            yield sha


def baseline(report, repo, base):
    actions = f"repos/{repo}/actions"
    deadline = time.monotonic() + 30

    def request(endpoint):
        if time.monotonic() >= deadline:
            raise TimeoutError("Comparison time limit")
        return api(endpoint)

    choices = {}
    for attempt, item in candidates(actions, report["service"], base, request):
        if not item["expired"] and 0 < item["size_in_bytes"] <= 8 * 1024 * 1024:
            sha = item["workflow_run"]["head_sha"]
            choices.setdefault(sha, []).append((attempt, item))
    if not choices:
        return None
    checked = 0
    for sha in ancestors(repo, base["sha"], request):
        for attempt, item in choices.pop(sha, []):
            if checked >= 10:
                return None
            checked += 1
            try:
                before = comparable(actions, report, item, attempt, request)
            except LOOKUP_ERRORS as error:
                print(f"::warning::Skipped a base report ({type(error).__name__}).")
                continue
            if before:
                return before
        if not choices:
            break
    return None


def values(report):
    return (
        report["coverage"]["percent"],
        report["max_cyclomatic"],
        report["max_cognitive"],
        report["functions_over_50_code_lines"],
    )


def render(current, before):
    fields = ["Coverage", "Peak cyclomatic", "Peak cognitive", "Over 50 lines"]
    parts = [current["service"]]
    rows = []
    if before:
        rows = [
            f"### Change from base report `{before['revision'][:12]}`",
            "",
            "Metric | Base | PR | Change",
            "--- | ---: | ---: | ---:",
        ]
    else:
        rows.append("No comparable base report was available.")
    for i, (field, value) in enumerate(zip(fields, values(current), strict=True)):
        result = f"{value:.2f}%" if i == 0 else str(value)
        change = ""
        if before:
            old = values(before)[i]
            diff = round(value - old, 2)
            delta = f"{diff:+.2f} pp" if i == 0 else f"{diff:+d}"
            if not diff:
                delta = "0 pp" if i == 0 else "0"
            base = f"{old:.2f}%" if i == 0 else str(old)
            rows.append(f"{field} | {base} | {result} | {delta}")
            if diff:
                change = f" ({delta})"
        parts.append(f"{field} {result}{change}")
    return " · ".join(parts), "\n".join(rows) + "\n"


if __name__ == "__main__":
    path = Path(sys.argv[1])
    current = json.loads((path / "metrics.json").read_text())
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text())
    try:
        previous = baseline(
            current, os.environ["GITHUB_REPOSITORY"], event["pull_request"]["base"]
        )
        title, table = render(current, previous)
    except LOOKUP_ERRORS as error:
        print(f"::warning::Could not compare the base report ({type(error).__name__}).")
        title, table = render(current, None)
    with (path / "summary.md").open("a") as summary:
        summary.write("\n" + table)
    with Path(os.environ["GITHUB_OUTPUT"]).open("a") as output:
        print("check=" + title, file=output)
