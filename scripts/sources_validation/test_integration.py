import unittest
import integration as i


class PartitionTests(unittest.TestCase):
    def test_complement_keeps_new_names_and_non_test_entrypoints(self):
        names = ["TestOther", "Test", "TestNew", "Testother", "ExampleA", "FuzzSeed", "BenchmarkOnly"]
        a, b = i.groups(names)
        self.assertFalse(a & b)
        self.assertEqual(a, {"TestOther"})
        self.assertEqual(a | b, set(names) - {"BenchmarkOnly"})
        for bad in ([], ["TestOther"], ["TestOne", "TestX", "TestX"]):
            with self.assertRaises(ValueError):
                i.groups(bad)

    def test_package_coverage(self):
        self.assertEqual(i.other_packages(["s", "s/internal", "b"], "s"), ["s/internal", "b"])
        for bad in (["s"], ["s", "b", "b"], ["s", "s", "b"], ["a", "b"]):
            with self.assertRaises(ValueError):
                i.other_packages(bad, "s")

    def test_runtime_evidence(self):
        one = dict(Action="pass", Test="TestOne")
        optional = dict(Action="skip", Test=sorted(i.OPTIONAL)[0])
        self.assertEqual(i.verify([one, optional], {"TestOne", optional["Test"]}), (1, 1))
        for events in ([], [one, one], [one, dict(Action="fail")], [dict(one, Action="skip")],
                       [one, dict(one, Test="TestExtra")], [one, dict(Action="fail", Test="TestOne/sub")]):
            with self.assertRaises(ValueError):
                i.verify(events, {"TestOne"})


if __name__ == "__main__":
    unittest.main()
