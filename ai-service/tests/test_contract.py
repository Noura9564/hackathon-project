import unittest

from app.main import evaluate_products, interpret


class InterpretTests(unittest.TestCase):
    def test_extracts_headphones_category_and_budget(self):
        result = interpret({"user_message": "Find noise-cancelling headphones under €200 with Bluetooth"})
        proposal = result["intent_proposal"]
        self.assertEqual(proposal["category"], "headphones")
        self.assertEqual(proposal["max_price_cents"], 20000)
        self.assertEqual(result["status"], "ready_to_search")
        self.assertIn("noise cancelling", proposal["requirements"])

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
