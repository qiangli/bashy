"""Run with python3 -B examples/test_catalog.py from the checkout."""
import unittest

from find import CATALOG, ROOT, search


class CatalogTest(unittest.TestCase):
    def test_index(self):
        paths = {row["path"] for row in CATALOG}
        self.assertEqual(len(paths), len(CATALOG))
        families = {path.split("/")[0] for path in paths}
        for folder in ROOT.iterdir():
            if folder.is_dir() and not folder.name.startswith((".", "_")):
                self.assertIn(folder.name, families)
        for dag in ROOT.glob("dag/*/dag.md"):
            self.assertIn(dag.relative_to(ROOT).as_posix(), paths)
        for row in CATALOG:
            with self.subTest(name=row["name"]):
                entry = ROOT / row["path"]
                self.assertIn(ROOT, entry.resolve().parents)
                self.assertTrue(entry.is_file())
                self.assertEqual(search(row["name"])[0], row)
                if row.get("pick"):
                    self.assertTrue(row["verified"])
                    self.assertFalse(row["verified"].startswith("blocked"))
                if row["path"].startswith("dag/"):
                    text = entry.read_text(encoding="utf-8")
                    pinned = "Copy this file to the pinned checkout root" in text
                    self.assertEqual(pinned, "starter" in row)
                    if pinned:
                        self.assertEqual(row["starter"], entry.parent.name)
                        self.assertRegex(text, r"github.com/[^/]+/[^/]+/tree/[0-9a-f]{40}\)")
                        self.assertIn(row["license"], {"MIT", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause"})

    def test_tasks(self):
        cases = {
            "uptimekuma": "Uptime Kuma",
            "Uptime-Kuma": "Uptime Kuma",
            "uptime monitoring": "Uptime Kuma",
            "Find me an app to monitor website changes": "changedetection.io",
            "invoice processing": "Docling",
            "speech recognition": "WhisperX",
            "presentation generator": "Presenton",
            "web scraping": "Scrapling",
            "parts inventory": "InvenTree",
            "installed software": "Software inventory",
            "note taking": "Notes",
            "data visualization": "Chart",
        }
        for query, expected in cases.items():
            with self.subTest(query=query):
                self.assertEqual(search(query)[0]["name"], expected)
        self.assertEqual({r["name"] for r in search("inventory")}, {"InvenTree", "Software inventory"})
        self.assertEqual(search("no-such-widget"), [])
        self.assertEqual(search(""), [r for r in CATALOG if r.get("pick")])


if __name__ == "__main__":
    unittest.main()
