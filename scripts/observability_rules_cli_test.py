import pathlib
import sys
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


if __name__ == "__main__":
    unittest.main()
