import json
import subprocess
import sys
import unittest
from datetime import datetime

from agentdock.schedule_preview import CronSchedule, preview_tick


def instant(value):
    return datetime.fromisoformat(value)


class SchedulePreviewTests(unittest.TestCase):
    def test_cron_follows_gateway_day_rules_and_numeric_grammar(self):
        cases = [
            ("0 0 13 * 1", "2026-04-12T23:59:00Z", "2026-04-13T00:00:00Z"),
            ("0 0 12 * 1", "2026-04-12T00:00:00Z", "2026-04-13T00:00:00Z"),
            ("0 0 */2 * 1", "2026-04-12T00:00:00Z", "2026-04-13T00:00:00Z"),
            ("5-15/5,45 9 * * 7", "2026-04-12T09:10:15Z", "2026-04-12T09:15:00Z"),
            ("5/10 9 * * *", "2026-04-12T09:10:15Z", "2026-04-12T09:15:00Z"),
        ]
        for expression, after, expected in cases:
            with self.subTest(cron=expression):
                schedule = CronSchedule.parse(expression, "UTC")
                self.assertEqual(schedule.next_after(instant(after)), instant(expected))

    def test_cron_uses_absolute_minutes_across_dst_transitions(self):
        spring = CronSchedule.parse("30 2 * * *", "America/New_York")
        fall = CronSchedule.parse("30 1 * * *", "America/New_York")
        self.assertEqual(
            spring.next_after(instant("2026-03-08T06:59:00Z")),
            instant("2026-03-09T06:30:00Z"),
        )
        self.assertEqual(
            fall.next_after(instant("2026-11-01T05:30:00Z")),
            instant("2026-11-01T06:30:00Z"),
        )

    def test_invalid_cron_never_falls_back_to_local_timezone(self):
        for expression in ["0 0 * *", "60 0 * * *", "*/0 * * * *", "1-0 * * * *",
                           "*, * * * *", "0 0 * * 8", "1_0 * * * *", "０ * * * *"]:
            with self.subTest(cron=expression), self.assertRaises(ValueError):
                CronSchedule.parse(expression, "UTC")
        for zone in ["", "Local", "invalid/zone", "/UTC", "../UTC"]:
            with self.subTest(zone=zone), self.assertRaises(ValueError):
                CronSchedule.parse("* * * * *", zone)
        with self.assertRaisesRegex(ValueError, "offset"):
            CronSchedule.parse("* * * * *", "UTC").next_after(instant("2026-01-01T00:00:00"))

    def test_one_tick_matches_misfire_boundary_and_overlap_precedence(self):
        schedule = CronSchedule.parse("* * * * *", "UTC")
        due = instant("2026-01-01T00:00:00Z")
        cases = [
            ("2025-12-31T23:59:59Z", "skip", True, "not_due", "2026-01-01T00:00:00Z"),
            ("2026-01-01T00:00:59Z", "skip", True, "overlap", "2026-01-01T00:01:00Z"),
            ("2026-01-01T00:01:00Z", "skip", True, "misfire", "2026-01-01T00:02:00Z"),
            ("2026-01-01T00:10:05Z", "catch_up", False, "eligible", "2026-01-01T00:01:00Z"),
            ("2026-01-01T00:00:00Z", "skip", False, "eligible", "2026-01-01T00:01:00Z"),
        ]
        for tick, misfire, active_run, outcome, following in cases:
            with self.subTest(tick=tick, misfire=misfire):
                self.assertEqual(
                    preview_tick(schedule, due, instant(tick), misfire=misfire,
                                 overlap="skip", active_run=active_run),
                    {"outcome": outcome, "next_at": following},
                )
        self.assertEqual(preview_tick(schedule, due, due, active_run=True)["outcome"], "eligible")

    def test_cli_reports_local_and_utc_including_both_fall_occurrences(self):
        cmd = [sys.executable, "-B", "-m", "agentdock.schedule_preview", "30 1 * * *",
               "America/New_York", "--after", "2026-11-01T05:00:00Z", "--count", "2"]
        result = subprocess.run(cmd, capture_output=True, text=True, check=True)
        self.assertEqual(json.loads(result.stdout)["occurrences"], [
            {"utc": "2026-11-01T05:30:00Z", "local": "2026-11-01T01:30:00-04:00"},
            {"utc": "2026-11-01T06:30:00Z", "local": "2026-11-01T01:30:00-05:00"},
        ])
        invalid = subprocess.run(cmd + ["--tick", "2026-11-01T05:00:00Z"],
                                 capture_output=True, text=True)
        self.assertEqual(invalid.returncode, 2)
        self.assertIn("--due", invalid.stderr)
        self.assertEqual(invalid.stdout, "")


if __name__ == "__main__":
    unittest.main()
