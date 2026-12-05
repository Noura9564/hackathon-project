import unittest

from app.main import evaluate_products, interpret, parse_eur_cents


class InterpretTests(unittest.TestCase):
    def test_extracts_headphones_category_and_budget(self):
        result = interpret({"user_message": "Find noise-cancelling over-ear headphones under €200 with Bluetooth"})
        proposal = result["intent_proposal"]
        self.assertEqual(proposal["category"], "headphones")
        self.assertEqual(proposal["max_price_cents"], 20000)
        self.assertEqual(result["status"], "ready_to_search")
        self.assertIn("noise cancelling", proposal["requirements"])
        self.assertIn("over-ear", proposal["requirements"])

    def test_parses_european_and_us_price_formats(self):
        cases = {
            "1,000": 100000,
            "1.000": 100000,
            "200,50": 20050,
            "1.000,50": 100050,
            "1,000.50": 100050,
        }
        for raw, expected in cases.items():
            with self.subTest(raw=raw):
                self.assertEqual(parse_eur_cents(raw), expected)

    def test_extracts_thousands_budget(self):
        result = interpret({"user_message": "Find a portable laptop under €1,000"})
        self.assertEqual(result["intent_proposal"]["max_price_cents"], 100000)

    def test_asks_for_category_when_missing(self):
        result = interpret({"user_message": "Find me something useful"})
        self.assertEqual(result["status"], "needs_clarification")


class EvaluationTests(unittest.TestCase):
    def test_ranks_products_using_only_supplied_product_ids(self):
        result = evaluate_products({
            "intent": {"category": "headphones", "max_price_cents": 20000, "requirements": ["wireless"]},
            "products": [
                {"id": "headphones-under-budget", "name": "Wireless headphones", "description": "Bluetooth audio", "category": "headphones", "price_cents": 15000, "brand": "Demo", "tags": ["wireless"]},
                {"id": "expensive-laptop", "name": "Laptop", "description": "Computer", "category": "laptops", "price_cents": 150000, "brand": "Demo", "tags": []},
            ],
        })
        self.assertEqual(result["best_match_product_id"], "headphones-under-budget")
        self.assertEqual({item["product_id"] for item in result["recommendations"]}, {"headphones-under-budget", "expensive-laptop"})


if __name__ == "__main__":
    unittest.main()
