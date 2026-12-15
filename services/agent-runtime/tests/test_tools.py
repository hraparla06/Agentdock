import tempfile
import unittest
from pathlib import Path

from agentdock.tools import FixtureCounter


class FixtureCounterTests(unittest.TestCase):
    def test_reopened_provider_reuses_effect_and_rejects_changed_arguments(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "effects.sqlite"
            key = "61616161-6161-4161-8161-616161616161"
            provider = FixtureCounter(path)
            self.assertIsNone(provider.lookup(key))
            first = provider.apply(key, 2)
            reopened = FixtureCounter(path)
            self.assertEqual(reopened.lookup(key), first)
            self.assertEqual(reopened.apply(key, 2), first)
            with self.assertRaises(ValueError):
                reopened.apply(key, 3)
