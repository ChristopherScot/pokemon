import io
import json
import unittest
import zipfile
from unittest.mock import patch

from compare import baseline, render


def report(run, coverage, **overrides):
    return {
        "service": "web",
        "app_path": "apps/web",
        "schema_version": 1,
        "analyzer": "lizard-1.26.2",
        "revision": f"{run:040x}",
        "run_id": str(run),
        "run_attempt": "1",
        "coverage": {"unit": "lines", "percent": coverage},
        "max_cyclomatic": 15,
        "max_cognitive": 20,
        "functions_over_50_code_lines": 3,
        **overrides,
    }


class CompareTest(unittest.TestCase):
    def lookup(self, reports):
        current = report(6, 82)
        base = {"ref": "main", "repo": {"id": 9}, "sha": f"{5:040x}"}
        responses = {}
        artifacts = []
        for data in reports:
            run = int(data["run_id"])
            sha = f"{run:040x}"
            source = {
                "id": run,
                "head_branch": "main",
                "head_sha": sha,
                "repository_id": 9,
                "head_repository_id": 9,
            }
            artifacts.append(
                {
                    "name": "quality-web-1",
                    "workflow_run": source,
                    "expired": False,
                    "size_in_bytes": 500,
                    "id": run,
                }
            )
            responses[f"repos/demo/store/actions/runs/{run}"] = json.dumps(
                {
                    **source,
                    "event": "push",
                    "status": "completed",
                    "conclusion": "success",
                    "run_attempt": 2,
                }
            )
            archive = io.BytesIO()
            with zipfile.ZipFile(archive, "w") as z:
                z.writestr("metrics.json", json.dumps(data))
            responses[f"repos/demo/store/actions/artifacts/{run}/zip"] = (
                archive.getvalue()
            )
        responses["repos/demo/store/actions/artifacts?per_page=100&page=1"] = (
            json.dumps({"total_count": len(reports), "artifacts": artifacts})
        )
        responses[f"repos/demo/store/commits?sha={base['sha']}&per_page=100"] = (
            json.dumps(
                [
                    {"sha": f"{i:040x}", "parents": [{"sha": f"{i - 1:040x}"}]}
                    for i in range(5, 0, -1)
                ]
            )
        )
        with patch("compare.api", side_effect=responses.__getitem__) as get:
            result = baseline(current, "demo/store", base)
            self.calls = get.call_count
            return result

    def test_retried_ancestor_cannot_reverse_the_change(self):
        before = self.lookup([report(1, 60), report(5, 85)])
        title, table = render(report(6, 82), before)
        self.assertIn("82.00% (-3.00 pp)", title)
        self.assertIn("85.00% | 82.00% | -3.00 pp", table)

    def test_closest_compatible_ancestor_after_release_retry(self):
        before = self.lookup(
            [
                report(1, 60),
                report(4, 85, app_path="tools/web"),
                report(3, 76),
                report(5, 79, analyzer="other"),
            ]
        )
        self.assertEqual("3", before["run_id"])

    def test_first_match_stops_the_history_search(self):
        before = self.lookup([report(1, 60), report(2, 69), report(3, 75)])
        self.assertEqual("3", before["run_id"])
        self.assertEqual(4, self.calls)

    def test_wrong_revision_cannot_supply_a_comparison(self):
        current = report(6, 82)
        before = self.lookup([report(5, 88, revision="a" * 40)])
        self.assertIsNone(before)
        title, _ = render(current, before)
        self.assertIn("Peak cyclomatic 15", title)
        self.assertNotIn("pp", title)
