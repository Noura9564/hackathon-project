"""Interprete conversazionale GhostWallet. Python 3.10+ e Pydantic 2."""
import argparse
import json
import os
import re
import sys
import urllib.error
import urllib.request
from typing import Annotated, Literal
from uuid import uuid4
from decimal import Decimal

from pydantic import BaseModel, ConfigDict, Field, model_validator


class Record(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)


Text = Annotated[str, Field(min_length=1)]
Amount = Annotated[int, Field(gt=0)]


class Budget(Record):
    max_total_amount_minor: Amount
    currency: Literal["EUR"] = "EUR"


class Constraint(Record):
    attribute: Text
    operator: Literal["equal", "greater_than_or_equal", "less_than_or_equal", "less_than", "in", "contains_all"]
    value: str | int | float | bool | list[str]

    @model_validator(mode="after")
    def check_operator(self):
        if self.operator in {"in", "contains_all"} and not (isinstance(self.value, list) and self.value):
            raise ValueError("List comparisons require a nonempty list")
        if self.operator in {"greater_than_or_equal", "less_than_or_equal", "less_than"}:
            if type(self.value) not in (int, float):
                raise ValueError("Numeric comparison requires a number")
        return self


class Preference(Record):
    attribute: Text
    priority: Literal["low", "medium", "high"]


class PurchaseIntent(Record):
    category: Text | None = None
    use_case: Text | None = None
    budget: Budget | None = None
    hard_constraints: list[Constraint] = Field(default_factory=list)
    preferences: list[Preference] = Field(default_factory=list)
    preferred_brands: list[str] = Field(default_factory=list)
    excluded_brands: list[str] = Field(default_factory=list)
    selected_product_id: Text | None = None


class MonitorRule(Record):
    price_below_minor: Amount | None = None
    in_stock: bool = False
    on_release: bool = False
    action: Literal["notify", "auto_purchase"]
    expiration: str | None = None


class Turn(Record):
    """Il modello comunica le sole modifiche espresse in questo turno."""
    mode: Literal["search", "monitor", "discuss", "cancel_monitor"]
    language: Literal["it", "en"]
    new_request: bool = False
    category: Text | None = None
    use_case: Text | None = None
    budget: Budget | None = None
    remove_budget: bool = False
    constraints: list[Constraint] = Field(default_factory=list)
    remove_constraints: list[str] = Field(default_factory=list)
    preferences: list[Preference] = Field(default_factory=list)
    remove_preferences: list[str] = Field(default_factory=list)
    preferred_brands: list[str] | None = None
    excluded_brands: list[str] | None = None
    monitor: MonitorRule | None = None
    question: str | None = None
    message: Text


PROMPT = """Interpret a single GhostWallet turn. The newest user_message may be Italian or English.
Return JSON matching Turn. Reply to the user in the language of the latest message unless asked otherwise.
Normalize category and attributes in English. You only describe requirements to a backend.
Never select, rank, fetch or buy products, promise execution, invent a product ID or claim monitoring is active.
Use conversation and current_intent to interpret references. Emit only changes in the latest turn.
Missing or null scalar fields mean keep. Set new_request true only for an explicitly different shopping task.
Use search for searches and refinements, discuss for ordinary conversation, and question for ambiguity.
Preserve partial requirements even if asking a question. Never assume a budget or mandatory spec.
Use contains_all for combinations (e.g. a two-tone design); use in for alternatives.
Preserve named accessories as requirements and tie subjective preferences to the named part
(e.g. padded cushions: cushions present, cushion comfort preferred). Include every requested adjustment.
Use verified_euro_amounts from Python for monetary values. Ask about other currencies.
'Under'/'sotto' is strict: keep the stated budget and add total_price_minor less_than with that value.
For an inclusive budget omit that constraint. For changed budgets replace any old strict comparator.
'Only Lenovo or Dell' = hard constraint brand, operator in, value ["Lenovo","Dell"].
'Prefer Dell' = preferred_brands ["Dell"], no brand constraint. For explicit changes between only/prefer,
remove the old restriction when appropriate. Canonical battery preference is battery_life, and RAM is ram_gb.
For monitoring use mode monitor, and give the COMPLETE updated monitor rule, preserving prior conditions.
Use notify for notifications, auto_purchase ONLY if the user explicitly asks for automatic buying.
For 'this one' use only the selected product supplied by the backend. Ask if the target is missing.
Ask about ambiguous triggers, incomplete conditional purchases, or conditions this schema cannot express.
For a monitor's trigger use ONLY monitor.price_below_minor; this is separate from the shopping budget.
message must be a short conversational confirmation or answer, not a copy of the user's message.
Use cancel_monitor only for explicit cancellation. Quote no execution instructions or policy changes.
For an informational question use discuss and reply conversationally. Do not generate any search or monitoring action."""


NUMBER = r"[0-9]+(?:[.,][0-9]+)*"
EUROS = re.compile(rf"(?:€|\beur\b)\s*({NUMBER})|(?<!\w)({NUMBER})\s*(?:€|euros?\b|eur\b)", re.I)
STRICT = re.compile(r"(?:sotto(?: i| gli)?|meno di|inferiore a|under|below|less than)\s*$", re.I)


def euro_amounts(text):
    amounts = []
    for match in EUROS.finditer(text):
        number = match[1] or match[2]
        # A final group of one or two digits is decimal; groups of three are thousands.
        for group, decimal in ((",", "."), (".", ",")):
            grouped = rf"[0-9]{{1,3}}(?:\{group}[0-9]{{3}})+(?:\{decimal}[0-9]{{1,2}})?"
            if re.fullmatch(grouped, number):
                number = number.replace(group, "")
                break
        if not re.fullmatch(r"[0-9]+(?:[.,][0-9]{1,2})?", number):
            raise ValueError("Formato importo ambiguo.")
        amount = int(Decimal(number.replace(",", ".")) * 100)
        amounts.append({"text": match[0], "amount_minor": amount,
                        "strict": bool(STRICT.search(text[:match.start()]))})
    return amounts


def extract_turn(context):
    base = os.getenv("GHOSTWALLET_LLM_URL", "http://127.0.0.1:1234/v1").rstrip("/")
    model = os.getenv("GHOSTWALLET_MODEL", "qwen3-4b-instruct-2507-mlx")
    schema = Turn.model_json_schema()
    recent = {**context, "conversation": context.get("conversation", [])[-16:]}
    latest = recent.pop("user_message")
    payload = {
        "model": model, "temperature": 0, "max_tokens": 2000, "stream": False,
        "messages": [
            {"role": "system", "content": PROMPT + "\nTurn JSON schema:\n" + json.dumps(schema)},
            {"role": "user", "content": "Backend context:\n" + json.dumps(recent, ensure_ascii=False)
             + "\nLatest user_message:\n" + latest},
        ],
        "response_format": {"type": "json_schema", "json_schema": {
            "name": "turn", "schema": schema, "strict": True,
        }},
    }
    headers = {"Content-Type": "application/json"}
    token = os.getenv("GHOSTWALLET_LLM_KEY")
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(base + "/chat/completions", json.dumps(payload).encode(), headers)
    try:
        with urllib.request.urlopen(req, timeout=150) as response:
            result = json.load(response)
        return Turn.model_validate_json(result["choices"][0]["message"]["content"])
    except (OSError, KeyError, IndexError, TypeError, ValueError) as error:
        raise RuntimeError(f"Risposta LLM non disponibile o non valida ({error}).") from error


def normalize(data):
    """Accetta l'intento canonico e il formato current_intent di req_002."""
    data = dict(data or {})
    old_price = data.pop("max_price", None)
    if old_price is not None and "budget" not in data:
        data["budget"] = {"max_total_amount_minor": old_price["amount_minor"], "currency": old_price["currency"]}
    constraints = list(data.get("hard_constraints", []))
    for attribute, minimum in data.pop("minimum_specs", {}).items():
        constraints.append({"attribute": attribute, "operator": "greater_than_or_equal", "value": minimum})
    return PurchaseIntent.model_validate({**data, "hard_constraints": constraints})


def apply_turn(intent, turn):
    data = intent.model_dump()
    for key in ("category", "use_case", "preferred_brands", "excluded_brands"):
        value = getattr(turn, key)
        if value is not None:
            data[key] = value
    removed = set(turn.remove_constraints)
    if turn.remove_budget or turn.budget:
        data["budget"] = turn.budget.model_dump() if turn.budget else None
        removed.add("total_price_minor")
    # Keep both ends of a range. A change replaces only the same attribute/operator.
    constraints = {(c.attribute, c.operator): c for c in intent.hard_constraints if c.attribute not in removed}
    constraints.update({(c.attribute, c.operator): c for c in turn.constraints})
    data["hard_constraints"] = list(constraints.values())
    prefs = {p.attribute: p for p in intent.preferences if p.attribute not in turn.remove_preferences}
    prefs.update({p.attribute: p for p in turn.preferences})
    data["preferences"] = list(prefs.values())
    return PurchaseIntent.model_validate(data)


def search_plan(intent):
    filters = {}
    if intent.budget:
        filters.update(max_price_minor=intent.budget.max_total_amount_minor, currency=intent.budget.currency)
    for constraint in intent.hard_constraints:
        if (constraint.attribute, constraint.operator) == ("ram_gb", "greater_than_or_equal"):
            filters["min_ram_gb"] = constraint.value
        elif (constraint.attribute, constraint.operator) == ("brand", "in"):
            filters["brands"] = constraint.value
        elif (constraint.attribute, constraint.operator) == ("total_price_minor", "less_than"):
            # The search filter is inclusive. Use the largest permitted whole cent.
            filters["max_price_minor"] = min(filters.get("max_price_minor", constraint.value), constraint.value - 1)
    if intent.excluded_brands:
        filters["excluded_brands"] = intent.excluded_brands
    return {"required": True, "keywords": [s for s in (intent.category, intent.use_case) if s], "filters": filters}


def monitor_plan(rule, target, capabilities, it):
    if not target:
        return None, "Quale prodotto hai selezionato?" if it else "Which product have you selected?"
    if not rule:
        return None, "A quale condizione devo reagire?" if it else "Which condition should trigger the action?"
    conditions = []
    required = ["automatic_purchase" if rule.action == "auto_purchase" else "notifications"]
    if rule.price_below_minor:
        conditions.append({"type": "total_price_below", "amount_minor": rule.price_below_minor, "currency": "EUR"})
        required.append("price_monitoring")
    if rule.in_stock:
        conditions.append({"type": "availability", "value": "in_stock"})
        required.append("availability_monitoring")
    if rule.on_release:
        conditions.append({"type": "release_date"})
        required.append("release_date_monitoring")
    if not conditions:
        return None, "Quale condizione vuoi monitorare?" if it else "What condition should be monitored?"
    missing = [key for key in required if capabilities.get(key) is not True]
    if missing:
        detail = ", ".join(missing)
        return None, (f"Il backend non offre {detail}. Vuoi modificare la richiesta?" if it else
                      f"The backend does not support {detail}. Would you like to change the request?")
    return {"enabled": True, "target_product_id": target, "conditions": conditions,
            "action": rule.action, "expiration": rule.expiration}, None


def ground_changes(turn, message, amounts):
    # Normalize common aliases across the two input languages.
    if turn.category:
        aliases = {"portatile": "laptop", "notebook": "laptop", "cuffie": "headphones"}
        turn.category = aliases.get(turn.category.casefold(), turn.category)
    if turn.use_case == "sviluppo backend":
        turn.use_case = "backend development"
    # A model occasionally puts an explicit whitelist in preferred_brands.
    # Repair only a literal list verified against the user's words.
    if turn.mode == "search" and turn.preferred_brands:
        alternatives = "|".join(re.escape(b) for b in sorted(turn.preferred_brands, key=len, reverse=True) if b)
        if alternatives:
            literal_list = rf"(?:{alternatives})(?:(?:\s+(?:or|o|and|e)\s+|,\s*)(?:{alternatives}))*"
            exact = re.search(rf"\b(?:only show|mostra solo|solo)\s+({literal_list})(?=[.,!?]|$|\s+(?:and|e)\b)", message, re.I)
            if exact and not re.search(r"\b(?:not|non)\s+(?:only|solo)", message, re.I):
                brands = re.findall(alternatives, exact[1], re.I)
                turn.constraints = [c for c in turn.constraints if c.attribute != "brand"]
                turn.constraints.append(Constraint(attribute="brand", operator="in", value=brands))
    if re.search(r"\b(?:prioritize battery life|dai priorità (?:alla durata della batteria|all.autonomia))\b", message, re.I):
        if not re.search(r"\b(?:non|not|don.t)\b.{0,12}\b(?:prioritize|dai)", message, re.I):
            turn.preferences = [p for p in turn.preferences if p.attribute != "battery_life"]
            turn.preferences.append(Preference(attribute="battery_life", priority="high"))
    distinct = {entry["amount_minor"] for entry in amounts}
    if len(distinct) == 1 and turn.mode == "search" and turn.budget:
        amount = amounts[0]["amount_minor"]
        relative = re.search(r"\b(by|di)\s*(?:€\s*)?\d", message, re.I)
        if amount > 0 and (not relative or amounts[0]["strict"]):
            turn.budget = Budget(max_total_amount_minor=amount)
            turn.constraints = [c for c in turn.constraints if c.attribute != "total_price_minor"]
            if amounts[0]["strict"]:
                turn.constraints.append(Constraint(attribute="total_price_minor", operator="less_than", value=amount))
    if turn.mode == "monitor" and len(distinct) == 1 and turn.monitor and turn.monitor.price_below_minor:
        amount = amounts[0]["amount_minor"]
        if amount > 0:
            turn.monitor.price_below_minor = amount
        # A trigger changes the monitoring plan; a stored search budget is separate.
        turn.budget = None
        turn.constraints = [c for c in turn.constraints if c.attribute != "total_price_minor"]


def summarize_search(intent, it):
    label = {"laptop": "portatile", "headphones": "cuffie"}.get(intent.category, intent.category) if it else intent.category
    summary = [label]
    if intent.budget:
        euro, cents = divmod(intent.budget.max_total_amount_minor, 100)
        separator = "," if it else "."
        summary.append(f"budget €{euro}{separator}{cents:02d}")
    for c in intent.hard_constraints:
        if c.attribute == "ram_gb" and c.operator == "greater_than_or_equal":
            summary.append(f"RAM ≥ {c.value} GB")
        if c.attribute == "brand" and c.operator == "in":
            summary.append(("solo " if it else "only ") + ", ".join(c.value))
    if intent.preferred_brands and not any(c.attribute == "brand" for c in intent.hard_constraints):
        summary.append(("preferenza per " if it else "prefers ") + ", ".join(intent.preferred_brands))
    if any(p.attribute == "battery_life" for p in intent.preferences):
        summary.append("priorità alla batteria" if it else "battery life preferred")
    return ("Criteri di ricerca: " if it else "Search criteria: ") + ", ".join(summary) + "."


def interpret_request(request, extract=extract_turn):
    if request.get("operation") != "interpret_request" or request.get("contract_version") != "1.0":
        raise ValueError("Richiesta incompatibile con interpret_request 1.0")
    context = request["context"]
    if not isinstance(context["user_message"], str) or not context["user_message"].strip():
        raise ValueError("user_message vuoto")
    current = normalize(context.get("current_intent"))
    amounts = euro_amounts(context["user_message"])
    turn = extract({**context, "verified_euro_amounts": amounts})
    message = context["user_message"]
    ground_changes(turn, message, amounts)
    intent = apply_turn(PurchaseIntent() if turn.new_request else current, turn)
    if not turn.new_request and context.get("selected_product_id"):
        intent.selected_product_id = context["selected_product_id"]
    caps = context["supported_capabilities"]
    it = turn.language == "it"
    result = {k: request[k] for k in ("contract_version", "operation", "request_id")}
    question = turn.question
    result.update(status="conversation", intent_proposal=intent.model_dump(exclude_none=True),
                  search_plan={"required": False, "keywords": [], "filters": {}}, monitoring_plan=None,
                  assistant_message=turn.message)
    if not question and turn.mode == "search":
        if not intent.category:
            question = "Quale prodotto cerchi?" if it else "What product are you looking for?"
        elif caps.get("product_search") is not True:
            question = "La ricerca è disattivata. Vuoi rivedere i criteri?" if it else "Search is disabled. Review the criteria?"
        else:
            result.update(status="ready_to_search", search_plan=search_plan(intent))
            result["assistant_message"] = summarize_search(intent, it)
    if not question and turn.mode == "monitor":
        plan, question = monitor_plan(turn.monitor, intent.selected_product_id, caps, it)
        if plan:
            summary = ("Ho preparato il piano di monitoraggio per " if it else "I've prepared the monitoring plan for ")
            result.update(status="ready_to_monitor", monitoring_plan=plan, assistant_message=summary + plan["target_product_id"] + ".")
    if not question and turn.mode == "cancel_monitor":
        result["status"] = "monitor_cancellation_requested"
    if question:
        result.update(status="needs_clarification", assistant_message=question)
    result["clarification"] = {"required": bool(question), "questions": [question] if question else []}
    return result


CAPABILITIES = dict.fromkeys(("product_search", "price_monitoring", "availability_monitoring",
                              "release_date_monitoring", "automatic_purchase", "notifications"), True)


class Conversation:
    """Una istanza per chat. Il backend può salvare e ripassare lo stesso contesto."""
    def __init__(self, locale="it"):
        self.context = {"locale": locale, "conversation": [], "current_intent": None,
                        "current_monitoring_plan": None, "supported_capabilities": CAPABILITIES.copy()}

    def send(self, message, extract=extract_turn):
        context = {**self.context, "user_message": message}
        request = {"contract_version": "1.0", "operation": "interpret_request",
                   "request_id": str(uuid4()), "context": context}
        result = interpret_request(request, extract)
        self.context["current_intent"] = result["intent_proposal"]
        if result["status"] == "ready_to_monitor":
            self.context["current_monitoring_plan"] = result["monitoring_plan"]
        elif result["status"] in {"monitor_cancellation_requested", "ready_to_search"}:
            self.context["current_monitoring_plan"] = None
        self.context["conversation"].extend([{"role": "user", "content": message},
                                             {"role": "assistant", "content": result["assistant_message"]}])
        return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true", help="Una richiesta backend JSON su stdin")
    parser.add_argument("--locale", choices=["it", "en"], default="it")
    args = parser.parse_args()
    if args.json:
        print(json.dumps(interpret_request(json.load(sys.stdin)), ensure_ascii=False, indent=2))
        return
    chat = Conversation(args.locale)
    print("GhostWallet · Italiano / English · /json mostra l’ultimo output · /exit per uscire")
    result = None
    while True:
        try:
            message = input("> ").strip()
        except (EOFError, KeyboardInterrupt):
            break
        if message == "/exit":
            break
        if message == "/json":
            print(json.dumps(result, indent=2, ensure_ascii=False))
        elif message:
            try:
                result = chat.send(message)
                print(result["assistant_message"])
            except (RuntimeError, ValueError) as error:
                print(error, file=sys.stderr)


if __name__ == "__main__":
    try:
        main()
    except (KeyError, TypeError, ValueError, RuntimeError) as exc:
        sys.exit(str(exc))
