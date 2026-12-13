import json
import pathlib
import sys
import tempfile
import unittest

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))

import observability_rules_cli


class ObservabilityRulesCliTest(unittest.TestCase):
    def test_packaging_prometheus_rules_cover_required_alerts_and_metrics(self):
        content = observability_rules_cli.read_rules(observability_rules_cli.DEFAULT_RULES)
        results = observability_rules_cli.validate_rules(content)

        self.assertEqual(observability_rules_cli.result_exit_code(results), 0, results)

    def test_missing_required_alert_fails_validation(self):
        content = """
groups:
  - name: vela.test
    rules:
      - alert: VelaAPIDown
        expr: up{job="vela"} == 0
"""

        results = observability_rules_cli.validate_rules(content)

        self.assertEqual(observability_rules_cli.result_exit_code(results), 1)
        self.assertTrue(any(result.name == "Required alerts" and result.status == "fail" for result in results))

    def test_missing_secret_reference_alert_or_metric_fails_validation(self):
        content = observability_rules_cli.read_rules(observability_rules_cli.DEFAULT_RULES)

        missing_alert = content.replace("VelaSecretReferenceInventoryDrift", "VelaSecretReferenceOther")
        alert_results = observability_rules_cli.validate_rules(missing_alert)
        self.assertEqual(observability_rules_cli.result_exit_code(alert_results), 1)
        self.assertTrue(
            any(
                result.name == "Required alerts"
                and result.status == "fail"
                and "VelaSecretReferenceInventoryDrift" in result.detail
                for result in alert_results
            ),
            alert_results,
        )

        missing_metric = content.replace("vela_secret_reference_inventory_up", "vela_other_metric")
        metric_results = observability_rules_cli.validate_rules(missing_metric)
        self.assertEqual(observability_rules_cli.result_exit_code(metric_results), 1)
        self.assertTrue(
            any(
                result.name == "Known metrics referenced"
                and result.status == "fail"
                and "vela_secret_reference_inventory_up" in result.detail
                for result in metric_results
            ),
            metric_results,
        )

    def test_repo_grafana_dashboards_pass_validation(self):
        results = observability_rules_cli.validate_dashboards_dir(observability_rules_cli.DEFAULT_DASHBOARDS_DIR)
        self.assertEqual(observability_rules_cli.result_exit_code(results), 0, results)
        names = {result.name for result in results}
        self.assertIn("Grafana dashboard (vela-overview-dashboard.json)", names)
        self.assertIn("Grafana dashboard (vela-gitlab-provider-dashboard.json)", names)

    def test_overview_dashboard_uses_only_known_alert_metrics(self):
        overview = observability_rules_cli.DEFAULT_DASHBOARDS_DIR / "vela-overview-dashboard.json"
        results = observability_rules_cli.validate_dashboard(
            overview,
            allowed_metrics=observability_rules_cli.KNOWN_METRICS,
        )
        self.assertEqual(observability_rules_cli.result_exit_code(results), 0, results)

    def test_grafana_dashboard_rejects_invalid_json_missing_fields_and_unknown_metrics(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = pathlib.Path(tmp)

            bad_json = tmp_dir / "broken.json"
            bad_json.write_text("{not-json", encoding="utf-8")
            self.assertEqual(
                observability_rules_cli.result_exit_code(observability_rules_cli.validate_dashboard(bad_json)),
                1,
            )

            no_title = tmp_dir / "no-title.json"
            no_title.write_text(json.dumps({"title": "", "panels": [{"title": "P1", "targets": [{"expr": "up"}]}]}), encoding="utf-8")
            self.assertEqual(
                observability_rules_cli.result_exit_code(observability_rules_cli.validate_dashboard(no_title)),
                1,
            )

            no_panels = tmp_dir / "no-panels.json"
            no_panels.write_text(json.dumps({"title": "Empty", "panels": []}), encoding="utf-8")
            self.assertEqual(
                observability_rules_cli.result_exit_code(observability_rules_cli.validate_dashboard(no_panels)),
                1,
            )

            unknown_metric = tmp_dir / "unknown-metric.json"
            unknown_metric.write_text(
                json.dumps(
                    {
                        "title": "Bad Metric",
                        "panels": [
                            {
                                "title": "Fake panel",
                                "targets": [{"expr": "sum(vela_nonexistent_metric_total)"}],
                            }
                        ],
                    }
                ),
                encoding="utf-8",
            )
            unknown_results = observability_rules_cli.validate_dashboard(unknown_metric)
            self.assertEqual(observability_rules_cli.result_exit_code(unknown_results), 1)
            self.assertIn("vela_nonexistent_metric_total", unknown_results[0].detail)

            quoted_literal_only = tmp_dir / "quoted-ok.json"
            quoted_literal_only.write_text(
                json.dumps(
                    {
                        "title": "Quoted Label OK",
                        "panels": [
                            {
                                "title": "API",
                                "targets": [{"expr": 'max(up{job="vela_custom_job"})'}],
                            }
                        ],
                    }
                ),
                encoding="utf-8",
            )
            quoted_results = observability_rules_cli.validate_dashboard(quoted_literal_only)
            self.assertEqual(observability_rules_cli.result_exit_code(quoted_results), 0, quoted_results)


if __name__ == "__main__":
    unittest.main()
