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
from decimal import ROUND_HALF_UP, Decimal

from pydantic import BaseModel, ConfigDict, Field, model_validator


class Record(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)


# Valute gestite. Gli importi sono sempre in unità minori (centesimi; lo yen non ha decimali). Nessuna conversione tra valute.
CURRENCIES = ("EUR", "USD", "GBP", "CHF", "JPY")
MINOR_DIGITS = {"JPY": 0}
SYMBOLS = {"EUR": "€", "USD": "$", "GBP": "£", "JPY": "¥"}

Text = Annotated[str, Field(min_length=1)]
Amount = Annotated[int, Field(gt=0)]


class Budget(Record):
    max_total_amount_minor: Amount
    currency: Literal["EUR", "USD", "GBP", "CHF", "JPY"] = "EUR"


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
    """Solo le condizioni espresse in questo turno: Python le unisce al piano corrente."""
    price_below_minor: Amount | None = None
    in_stock: bool | None = None
    on_release: bool | None = None
    action: Literal["notify", "auto_purchase"] | None = None
    expiration: str | None = None
    currency: Literal["EUR", "USD", "GBP", "CHF", "JPY"] | None = None


class Turn(Record):
    """Il modello comunica le sole modifiche espresse in questo turno."""
    mode: Literal["search", "monitor", "discuss", "cancel_monitor"]
    language: Literal["it", "en"]
    new_request: bool = False
    category: Text | None = None
    use_case: Text | None = None
    budget: Budget | None = None
    budget_delta_minor: int | None = None  # variazione relativa (es. "abbassa di 100 €" = -10000)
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
Missing or null scalar fields mean keep. Set new_request true only when the user abandons the current product for a different one ('I don't need it anymore, now I want X').
Changing budget, brand, RAM or any other detail of the same product is NEVER new_request.
excluded_brands only when the user explicitly rejects a brand ('without Lenovo', 'no Lenovo'); 'prefer Dell but not only Dell' excludes nothing.
Words like high/low are priorities: put them in preferences, never as constraint values.
Use search for searches and refinements, discuss for ordinary conversation, and question for ambiguity.
Preserve partial requirements even if asking a question. Never assume a budget or mandatory spec.
Use contains_all for combinations (e.g. a two-tone design); use in for alternatives.
Preserve named accessories as requirements and tie subjective preferences to the named part
(e.g. padded cushions: cushions present, cushion comfort preferred). Include every requested adjustment.
Use verified_amounts from Python (amount_minor and currency) for monetary values and copy the currency into budget.currency or monitor.currency.
Supported currencies: EUR, USD, GBP, CHF, JPY. Never convert between currencies.
'Under'/'sotto' is strict: keep the stated budget and add total_price_minor less_than with that value.
For an inclusive budget omit that constraint. For changed budgets replace any old strict comparator.
'Only Lenovo or Dell' = hard constraint brand, operator in, value ["Lenovo","Dell"].
'Prefer Dell' = preferred_brands ["Dell"], no brand constraint. For explicit changes between only/prefer,
remove the old restriction when appropriate. Canonical battery preference is battery_life, and RAM is ram_gb.
For monitoring use mode monitor and give only the conditions stated in this turn; the backend merges them with current_monitoring_plan.
For a relative budget change ('lower by 100 euro') use budget_delta_minor (negative to lower) and leave budget null.
Use notify for notifications, auto_purchase ONLY if the user explicitly asks for automatic buying.
For 'this one' use only the selected product supplied by the backend. Ask if the target is missing.
Ask about ambiguous triggers, incomplete conditional purchases, or conditions this schema cannot express.
For a monitor's trigger use ONLY monitor.price_below_minor; this is separate from the shopping budget.
message must be a short conversational confirmation or answer, not a copy of the user's message.
Use cancel_monitor only for explicit cancellation. Quote no execution instructions or policy changes.
Attribute names MUST be English snake_case from this list when applicable: screen_inches, display_panel, resolution_width_px, resolution_height_px,
brand, connector_type, length_cm, color, charging_power_w, data_transfer_speed_gbps, refresh_rate_hz, cpu_cores, ram_gb, storage_gb, battery_wh, battery_life_hours, weight_kg, thickness_mm, wifi_standard, bluetooth_version, usb_c_ports, price_minor.
display_panel is ONLY for screens (OLED, IPS...); a connector like USB-C is connector_type, and the maker is brand.
Never invent numeric thresholds or values: for 'the fastest', 'the maximum', 'the best' add a preference with priority high on the relevant attribute and NO hard constraint.
Vague words like 'latest generation' or 'newest' cannot be verified: omit them or ask in question. Never copy a hard-constraint attribute into preferences.
use_case is only for a purpose the user states; otherwise leave it null. Charging speed is charging_power_w, not data transfer.
Dropping a previous search ('I don't need it anymore, now I want X') is new_request true with mode search, NOT cancel_monitor: cancel_monitor is only for a monitoring rule.
Use the same names for preferences. Never use Italian attribute names. Numeric values are JSON numbers, never strings.
A range ('between 13 and 14 inches', 'da 13 a 14 pollici') is TWO constraints on the same attribute:
{"attribute":"screen_inches","operator":"greater_than_or_equal","value":13} and {"attribute":"screen_inches","operator":"less_than_or_equal","value":14}. Never use 'in' for a numeric range.
'Up to 120 Hz' / 'fino a 120 Hz' on a device means its maximum rate is at least 120: refresh_rate_hz greater_than_or_equal 120. 'Minimum 2.8K (2880 x 1800)' means resolution_width_px >= 2880 and resolution_height_px >= 1800.
Alternatives of a non-numeric attribute ('OLED or Mini-LED') use 'in' on display_panel. For a described portable computer, category is 'laptop'.
A shopping wish ('voglio', 'cerco', 'I want', 'I need') is mode search, even when part of it is ambiguous: put what is certain in category
(e.g. 'playstation 5') and write the clarifying question in the question field, never only inside message.
If a word could mean a different product (e.g. DLC = downloadable content, not a console; maybe the user meant 'disc'), keep the certain part and ask which is meant.
For an informational question use discuss and reply conversationally. Do not generate any search or monitoring action."""


NUMBER = r"[0-9]+(?:[.,][0-9]+)*"
CODES = "EUR|USD|GBP|CHF|JPY|CAD|AUD|CNY|INR|SEK|NOK|DKK|PLN|CZK|HUF|RON|TRY|BRL|MXN|KRW|AED|SAR|ZAR|HKD|SGD|NZD"
WORDS = r"euros?|dollar[io]?|dollars?|sterline|pounds?|franchi|francs?|yen"
MONEY = re.compile(rf"(?P<pre>€|\$|£|¥|\b(?:{CODES})\b)\s*(?P<n1>{NUMBER})"
                   rf"|(?<!\w)(?P<n2>{NUMBER})\s*(?P<post>€|\$|£|¥|\b(?:{CODES}|{WORDS})\b)", re.I)
STRICT = re.compile(r"(?:sotto(?: i| gli)?|meno di|inferiore a|under|below|less than)\s*$", re.I)


def currency_of(mark):
    """Simbolo, parola o codice ISO -> codice ISO (il "$" è USD, la "¥" è JPY)."""
    m = mark.casefold()
    if m == "€" or m.startswith("eur"):
        return "EUR"
    if m == "$" or m.startswith("dollar"):
        return "USD"
    if m == "£" or m.startswith(("pound", "sterlin")):
        return "GBP"
    if m == "¥" or m == "yen":
        return "JPY"
    if m.startswith("franc"):
        return "CHF"
    return m.upper()


def money_amounts(text):
    amounts = []
    for match in MONEY.finditer(text):
        number = match["n1"] or match["n2"]
        currency = currency_of(match["pre"] or match["post"])
        # A final group of one or two digits is decimal; groups of three are thousands.
        for group, decimal in ((",", "."), (".", ",")):
            grouped = rf"[0-9]{{1,3}}(?:\{group}[0-9]{{3}})+(?:\{decimal}[0-9]{{1,2}})?"
            if re.fullmatch(grouped, number):
                number = number.replace(group, "")
                break
        if not re.fullmatch(r"[0-9]+(?:[.,][0-9]{1,2})?", number):
            raise ValueError("Formato importo ambiguo.")
        scale = 10 ** MINOR_DIGITS.get(currency, 2)
        amount = int((Decimal(number.replace(",", ".")) * scale).to_integral_value(ROUND_HALF_UP))
        amounts.append({"text": match[0], "amount_minor": amount, "currency": currency,
                        "strict": bool(STRICT.search(text[:match.start()]))})
    return amounts


euro_amounts = money_amounts  # nome storico


def format_money(minor, currency, it):
    digits = MINOR_DIGITS.get(currency, 2)
    major, fraction = divmod(minor, 10 ** digits)
    body = str(major) + ((("," if it else ".") + f"{fraction:0{digits}d}") if digits else "")
    return SYMBOLS[currency] + body if currency in SYMBOLS else f"{currency} {body}"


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
    error = None
    for attempt in range(2):
        if error is not None:  # un solo nuovo tentativo, mostrando al modello perché il JSON era invalido
            payload["messages"] = payload["messages"][:2] + [
                {"role": "user", "content": f"The previous JSON was invalid: {str(error)[:400]}. Return corrected JSON only."}]
        req = urllib.request.Request(base + "/chat/completions", json.dumps(payload).encode(), headers)
        try:
            with urllib.request.urlopen(req, timeout=150) as response:
                result = json.load(response)
            choice = result["choices"][0]
            if choice.get("finish_reason") == "length":  # rigenerare darebbe lo stesso risultato
                raise RuntimeError("Risposta del modello troncata: la richiesta è troppo lunga, provala in più messaggi.")
            return Turn.model_validate_json(choice["message"]["content"])
        except ValueError as exc:  # JSON o schema non validi: ritenta
            error = exc
        except (OSError, KeyError, IndexError, TypeError) as exc:  # server non raggiungibile: inutile ritentare
            raise RuntimeError(f"Risposta LLM non disponibile o non valida ({exc}).") from exc
    raise RuntimeError(f"Risposta LLM non disponibile o non valida ({error}).") from error


def normalize(data):
    """Accetta l'intento canonico e il formato current_intent di req_002."""
    data = dict(data or {})
    old_price = data.pop("max_price", None)
    if old_price is not None and "budget" not in data:
        data["budget"] = {"max_total_amount_minor": old_price["amount_minor"], "currency": old_price.get("currency", "EUR")}
    constraints = list(data.get("hard_constraints", []))
    for attribute, minimum in data.pop("minimum_specs", {}).items():
        constraints.append({"attribute": attribute, "operator": "greater_than_or_equal", "value": minimum})
    return PurchaseIntent.model_validate({**data, "hard_constraints": constraints})


CHOICE = {"equal", "in"}


def conflicts(old, new):
    """True se `new` sostituisce `old`: stesso attributo e stessa famiglia di confronto.
    equal/in si sostituiscono a vicenda (e annullano i limiti numerici sullo stesso attributo);
    un limite numerico sostituisce solo lo stesso operatore, così un intervallo resta intero."""
    if old.attribute != new.attribute:
        return False
    if new.operator == "contains_all" or old.operator == "contains_all":
        return old.operator == new.operator
    if new.operator in CHOICE or old.operator in CHOICE:
        return True
    return old.operator == new.operator


def apply_turn(intent, turn):
    data = intent.model_dump()
    for key in ("category", "use_case", "preferred_brands", "excluded_brands"):
        value = getattr(turn, key)
        if value is not None:
            data[key] = value
    removed = set(turn.remove_constraints)
    if turn.budget_delta_minor and not turn.budget and intent.budget and not turn.remove_budget:
        new_total = intent.budget.max_total_amount_minor + turn.budget_delta_minor
        if new_total <= 0:
            raise ValueError("Il budget risultante non sarebbe positivo")
        turn.budget = Budget(max_total_amount_minor=new_total, currency=intent.budget.currency)
    if turn.remove_budget or turn.budget:
        data["budget"] = turn.budget.model_dump() if turn.budget else None
        removed.add("total_price_minor")
    # Keep both ends of a range; a new constraint replaces the old ones it contradicts.
    constraints = [c for c in intent.hard_constraints if c.attribute not in removed]
    for new in turn.constraints:
        constraints = [c for c in constraints if not conflicts(c, new)]
        constraints.append(new)
    data["hard_constraints"] = constraints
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
        elif (constraint.attribute, constraint.operator) == ("brand", "equal") and isinstance(constraint.value, str):
            filters["brands"] = [constraint.value]
        elif (constraint.attribute, constraint.operator) == ("total_price_minor", "less_than"):
            # The search filter is inclusive. Use the largest permitted whole cent.
            filters["max_price_minor"] = min(filters.get("max_price_minor", constraint.value), constraint.value - 1)
    if intent.excluded_brands:
        filters["excluded_brands"] = intent.excluded_brands
    return {"required": True, "keywords": [s for s in (intent.category, intent.use_case) if s], "filters": filters}


def merge_monitor(rule, plan):
    """Unisce le condizioni di questo turno con il piano di monitoraggio corrente."""
    if not plan:
        return rule
    merged = {"action": plan.get("action"), "expiration": plan.get("expiration")}
    for cond in plan.get("conditions", []):
        if cond.get("type") == "total_price_below":
            merged["price_below_minor"] = cond["amount_minor"]
            merged["currency"] = cond.get("currency")
        elif cond.get("type") == "availability":
            merged["in_stock"] = True
        elif cond.get("type") == "release_date":
            merged["on_release"] = True
    if rule:
        merged.update(rule.model_dump(exclude_none=True))
    return MonitorRule.model_validate(merged)


def monitor_plan(rule, target, capabilities, it, default_currency="EUR"):
    if not target:
        return None, "Quale prodotto hai selezionato?" if it else "Which product have you selected?"
    if not rule:
        return None, "A quale condizione devo reagire?" if it else "Which condition should trigger the action?"
    if not rule.action:
        return None, ("Vuoi solo una notifica o un acquisto automatico?" if it else
                      "Do you want a notification only, or an automatic purchase?")
    if rule.action == "auto_purchase" and not rule.price_below_minor:
        return None, ("Per l'acquisto automatico serve un prezzo massimo: fino a quanto posso spendere?" if it else
                      "Automatic purchase needs a maximum price: how much can I spend at most?")
    conditions = []
    required = ["automatic_purchase" if rule.action == "auto_purchase" else "notifications"]
    if rule.price_below_minor:
        conditions.append({"type": "total_price_below", "amount_minor": rule.price_below_minor,
                           "currency": rule.currency or default_currency})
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


LOWER = r"(?:abbass|ridu[cz]|diminuisc|scend|lower|reduc|decreas|drop|cut)"
RAISE = r"(?:alz|aument|increment|sal[ia]|raise|increas|bump)"


def relative_sign(message):
    """-1/+1 se il messaggio chiede una variazione relativa del budget ("abbassa di 100 €"), altrimenti 0.
    Serve un verbo di variazione seguito da "di"/"by": "un portatile di 1000 euro" resta assoluto."""
    for sign, verbs in ((-1, LOWER), (1, RAISE)):
        if re.search(rf"\b{verbs}\w*\b[^.;!?]{{0,40}}?\b(?:di|by)\s*(?:€\s*)?\d", message, re.I):
            return sign
    return 0


NEW_TASK = re.compile(r"non mi serve (?:più|piu)|ora voglio|nuova ricerca|ricomincia|cambia prodotto|start over|new search|"
                      r"never ?mind|forget (?:it|that|about)|i don.t need (?:it|that)", re.I)
PRIORITY_WORDS = {"high": "high", "alta": "high", "alto": "high", "medium": "medium", "media": "medium",
                  "medio": "medium", "low": "low", "bassa": "low", "basso": "low"}
EXCLUDE_CUE = (r"(?:senza|esclud\w*|evita\w*|tranne|eccetto|non(?!\s+solo)|no|except|exclud\w*|without|avoid\w*|"
               r"not(?!\s+only)|don.t want)")


ATTRIBUTE_ALIASES = {
    "diagonale_display": "screen_inches", "diagonale": "screen_inches", "screen_size": "screen_inches",
    "display_size": "screen_inches", "display_technology": "display_panel", "tecnologia_display": "display_panel",
    "frequenza_aggiornamento": "refresh_rate_hz", "refresh_rate": "refresh_rate_hz", "ram": "ram_gb",
    "memoria_ram": "ram_gb", "archiviazione": "storage_gb", "storage": "storage_gb", "ssd_gb": "storage_gb",
    "peso": "weight_kg", "weight": "weight_kg", "spessore": "thickness_mm", "thickness": "thickness_mm",
    "batteria_wh": "battery_wh", "autonomia": "battery_life_hours", "battery_life": "battery_life_hours",
    "core_cpu": "cpu_cores", "numero_core": "cpu_cores", "risoluzione_display": "resolution_width_px",
}


def canonical_attribute(name):
    key = name.strip().casefold().replace(" ", "_")
    return ATTRIBUTE_ALIASES.get(key, key)


def ground_changes(turn, message, amounts, current=None):
    # Normalize common aliases across the two input languages.
    if turn.category:
        aliases = {"portatile": "laptop", "notebook": "laptop", "cuffie": "headphones", "cavo": "cable",
                   "cavi": "cable", "felpa": "sweatshirt", "felpe": "sweatshirt", "scarpe": "shoes"}
        category = turn.category.casefold()
        turn.category = aliases.get(category, turn.category)
        if re.search(r"portatil|laptop|notebook|computer portatile", category):
            turn.category = "laptop"
    # Un affinamento dello stesso prodotto non è una nuova richiesta (il 4B abusa di new_request).
    if turn.new_request and current and current.category:
        changed = bool(turn.category) and turn.category.casefold() != current.category.casefold()
        if not changed and not NEW_TASK.search(message):
            turn.new_request = False
    for item in (*turn.constraints, *turn.preferences):
        item.attribute = canonical_attribute(item.attribute)
    # "high"/"alta" sono priorità, non valori: diventano preferenze.
    kept = []
    for c in turn.constraints:
        values = c.value if isinstance(c.value, list) else [c.value]
        levels = {PRIORITY_WORDS.get(v.casefold()) if isinstance(v, str) else None for v in values}
        if c.operator in CHOICE and len(levels) == 1 and None not in levels:
            turn.preferences.append(Preference(attribute=c.attribute, priority=levels.pop()))
        else:
            kept.append(c)
    turn.constraints = kept
    colors = {"bianco": "white", "nero": "black", "grigio": "gray", "blu": "blue", "rosso": "red", "verde": "green",
              "argento": "silver", "oro": "gold", "rosa": "pink", "giallo": "yellow", "arancione": "orange", "viola": "purple"}
    for c in turn.constraints:
        if c.attribute == "color":
            c.value = ([colors.get(v.casefold(), v) for v in c.value] if isinstance(c.value, list)
                       else colors.get(str(c.value).casefold(), c.value))
        elif c.attribute == "brand":  # "adidas" -> "Adidas"; lascia intatte le sigle come HP
            fix = lambda v: v.title() if v.islower() else v
            c.value = [fix(v) for v in c.value] if isinstance(c.value, list) else fix(c.value)
    if turn.preferred_brands:
        turn.preferred_brands = [b.title() if b.islower() else b for b in turn.preferred_brands]
    if turn.excluded_brands:
        turn.excluded_brands = [b.title() if b.islower() else b for b in turn.excluded_brands]
    # Marche escluse solo se l'utente le rifiuta davvero; quelle già escluse restano, le nuove si sommano.
    if turn.excluded_brands:
        known = list(current.excluded_brands) if current else []
        def supported(brand):
            return re.search(rf"\b{EXCLUDE_CUE}\b\W+(?:\w+\W+){{0,3}}{re.escape(brand)}", message, re.I)
        added = [b for b in turn.excluded_brands if supported(b)]
        turn.excluded_brands = list(dict.fromkeys([*known, *added])) if added else None
    # Una marca non è uno scopo d'uso (il modello a volte ce la mette).
    names = {b.casefold() for b in (turn.preferred_brands or [])}
    for c in turn.constraints:
        if c.attribute == "brand":
            names |= {str(v).casefold() for v in (c.value if isinstance(c.value, list) else [c.value])}
    if turn.use_case and turn.use_case.casefold() in names:
        turn.use_case = None
    # Valori non verificabili ("latest", "ultima generazione") non possono essere vincoli obbligatori.
    vague = {"latest", "newest", "best", "highest", "maximum", "max", "fastest", "ultima generazione", "ultimo modello",
             "massimo", "il migliore"}
    def is_vague(c):
        values = c.value if isinstance(c.value, list) else [c.value]
        return all(isinstance(v, str) and v.casefold() in vague for v in values)
    turn.constraints = [c for c in turn.constraints if not is_vague(c)]
    turn.remove_constraints = [canonical_attribute(a) for a in turn.remove_constraints]
    turn.remove_preferences = [canonical_attribute(a) for a in turn.remove_preferences]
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
    if re.search(r"\bpriorit(?:y|i[sz]e)\b[^.;]{0,15}\bbattery\b|\bpriorità (?:alla (?:durata della )?batteria|all.autonomia)\b", message, re.I):
        if not re.search(r"\b(?:non|not|don.t)\b.{0,12}\b(?:priorit|dai)", message, re.I):
            turn.preferences = [p for p in turn.preferences if p.attribute != "battery_life_hours"]
            turn.preferences.append(Preference(attribute="battery_life_hours", priority="high"))
    if not amounts and turn.budget:  # senza importo nel testo la valuta resta quella già in uso
        keep = current.budget.currency if (current and current.budget and not turn.new_request) else "EUR"
        turn.budget.currency = keep
    distinct = {entry["amount_minor"] for entry in amounts}
    if len(distinct) == 1 and turn.mode == "search":
        amount = amounts[0]["amount_minor"]
        sign = relative_sign(message)
        if sign and not amounts[0]["strict"]:
            # Variazione relativa: la somma la fa Python, non il modello.
            turn.budget, turn.budget_delta_minor = None, sign * amount
            turn.constraints = [c for c in turn.constraints if c.attribute != "total_price_minor"]
        elif amount > 0 and turn.budget:
            turn.budget, turn.budget_delta_minor = Budget(max_total_amount_minor=amount, currency=amounts[0]["currency"]), None
            turn.constraints = [c for c in turn.constraints if c.attribute != "total_price_minor"]
            if amounts[0]["strict"]:
                turn.constraints.append(Constraint(attribute="total_price_minor", operator="less_than", value=amount))
    if turn.mode == "monitor" and len(distinct) == 1 and turn.monitor and turn.monitor.price_below_minor:
        amount = amounts[0]["amount_minor"]
        if amount > 0:
            turn.monitor.price_below_minor = amount
            turn.monitor.currency = amounts[0]["currency"]
        # A trigger changes the monitoring plan; a stored search budget is separate.
        turn.budget = None
        turn.constraints = [c for c in turn.constraints if c.attribute != "total_price_minor"]


def summarize_search(intent, it):
    label = {"laptop": "portatile", "headphones": "cuffie", "cable": "cavo", "sweatshirt": "felpa", "shoes": "scarpe"}.get(intent.category, intent.category) if it else intent.category
    summary = [label]
    if intent.budget:
        summary.append("budget " + format_money(intent.budget.max_total_amount_minor, intent.budget.currency, it))
    for c in intent.hard_constraints:
        if c.attribute == "ram_gb" and c.operator == "greater_than_or_equal":
            summary.append(f"RAM ≥ {c.value} GB")
        if c.attribute == "brand" and c.operator in CHOICE:
            brands = c.value if isinstance(c.value, list) else [str(c.value)]
            summary.append(("solo " if it else "only ") + ", ".join(brands))
    shown = {"ram_gb", "brand", "total_price_minor"}
    symbol = {"equal": "=", "greater_than_or_equal": "≥", "less_than_or_equal": "≤", "less_than": "<"}
    for c in intent.hard_constraints:
        if c.attribute in shown:
            continue
        if c.operator in symbol:
            summary.append(f"{c.attribute} {symbol[c.operator]} {c.value}")
        else:
            joiner = " + " if c.operator == "contains_all" else " / "
            summary.append(f"{c.attribute}: " + joiner.join(c.value))
    if intent.use_case:
        summary.append(intent.use_case)
    if intent.preferred_brands and not any(c.attribute == "brand" for c in intent.hard_constraints):
        summary.append(("preferenza per " if it else "prefers ") + ", ".join(intent.preferred_brands))
    for p in intent.preferences:
        if p.attribute in {"battery_life", "battery_life_hours"}:
            summary.append("priorità alla batteria" if it else "battery life preferred")
        else:
            summary.append((f"preferenza {p.attribute}" if it else f"prefers {p.attribute}") + f" ({p.priority})")
    return ("Criteri di ricerca: " if it else "Search criteria: ") + ", ".join(summary) + "."


def interpret_request(request, extract=extract_turn):
    if request.get("operation") != "interpret_request" or request.get("contract_version") != "1.0":
        raise ValueError("Richiesta incompatibile con interpret_request 1.0")
    context = request["context"]
    if not isinstance(context["user_message"], str) or not context["user_message"].strip():
        raise ValueError("user_message vuoto")
    current = normalize(context.get("current_intent"))
    message = context["user_message"]
    result = {k: request[k] for k in ("contract_version", "operation", "request_id")}

    def clarify(text):
        """Risposta senza chiamare il modello: l'intento corrente resta invariato."""
        result.update(status="needs_clarification", intent_proposal=current.model_dump(exclude_none=True),
                      search_plan={"required": False, "keywords": [], "filters": {}}, monitoring_plan=None,
                      assistant_message=text, clarification={"required": True, "questions": [text]})
        return result

    pre_it = context.get("locale", "it") == "it"
    try:
        amounts = money_amounts(message)
    except ValueError:
        return clarify("Non ho capito bene l'importo: puoi riscriverlo, ad esempio 1200 o 1.200,50 €?" if pre_it else
                       "I couldn't read the amount: could you rewrite it, e.g. 1200 or 1,200.50 €?")
    supported = [c for c in (context.get("supported_currencies") or CURRENCIES) if c in CURRENCIES]
    codes = {a["currency"] for a in amounts}
    if len(codes) > 1:
        return clarify("Hai indicato importi in valute diverse e non converto: in quale valuta vuoi cercare?" if pre_it else
                       "You gave amounts in different currencies and I don't convert: which currency should I use?")
    if codes - set(supported):
        names = ", ".join(sorted(codes - set(supported)))
        return clarify(f"Non gestisco ancora {names}. Valute disponibili: {', '.join(supported)}." if pre_it else
                       f"I don't support {names} yet. Available currencies: {', '.join(supported)}.")
    msg_currency = next(iter(codes), None)
    turn = extract({**context, "verified_amounts": amounts})
    ground_changes(turn, message, amounts, current)
    it = turn.language == "it"
    if (turn.budget_delta_minor and current.budget and msg_currency and msg_currency != current.budget.currency
            and not turn.new_request):
        old = current.budget.currency
        return clarify(f"Il budget attuale è in {old} e l'importo è in {msg_currency}: non converto. Quale importo in {old}?" if it else
                       f"The current budget is in {old} and the amount is in {msg_currency}: I don't convert. What amount in {old}?")
    if turn.budget_delta_minor and not turn.budget and not turn.new_request and not current.budget:
        return clarify("Non c'è ancora un budget da modificare: quale importo massimo vuoi?" if it else
                       "There's no budget to adjust yet: what maximum amount do you want?")
    try:
        intent = apply_turn(PurchaseIntent() if turn.new_request else current, turn)
    except ValueError:
        return clarify("Con quella variazione il budget non sarebbe positivo: quale importo vuoi?" if it else
                       "That change would leave no positive budget: what amount do you want?")
    if not turn.new_request:
        selected = context.get("selected_product_id")
        if selected:
            intent.selected_product_id = selected
    # Le preferenze non ripetono i vincoli obbligatori già presenti.
    hard = {c.attribute for c in intent.hard_constraints}
    intent.preferences = [p for p in intent.preferences if p.attribute not in hard]
    hard_brands = {str(v).casefold() for c in intent.hard_constraints if c.attribute == "brand"
                   for v in (c.value if isinstance(c.value, list) else [c.value])}
    intent.preferred_brands = [b for b in intent.preferred_brands if b.casefold() not in hard_brands]
    # "Annulla" senza un monitor attivo non è una cancellazione di monitoraggio.
    if turn.mode == "cancel_monitor" and not context.get("current_monitoring_plan"):
        turn.mode = "search" if (turn.category or turn.new_request or intent.category) else "discuss"
    caps = context["supported_capabilities"]
    question = turn.question
    # Il modello a volte pone la domanda solo nel testo, in "discuss": se ha capito un prodotto, è una richiesta di chiarimento.
    if not question and turn.mode == "discuss" and turn.category and turn.message.rstrip().endswith("?"):
        question = turn.message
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
        current_plan = context.get("current_monitoring_plan")
        target = intent.selected_product_id or (current_plan or {}).get("target_product_id")
        rule = merge_monitor(turn.monitor, current_plan) if (turn.monitor or current_plan) else None
        plan, question = monitor_plan(rule, target, caps, it, intent.budget.currency if intent.budget else "EUR")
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
                        "current_monitoring_plan": None, "supported_capabilities": CAPABILITIES.copy(),
                        "supported_currencies": list(CURRENCIES)}

    def send(self, message, extract=extract_turn):
        context = {**self.context, "user_message": message}
        request = {"contract_version": "1.0", "operation": "interpret_request",
                   "request_id": str(uuid4()), "context": context}
        result = interpret_request(request, extract)
        self.context["current_intent"] = result["intent_proposal"]
        if result["status"] == "ready_to_monitor":
            self.context["current_monitoring_plan"] = result["monitoring_plan"]
        elif result["status"] == "monitor_cancellation_requested":
            self.context["current_monitoring_plan"] = None  # una ricerca NON annulla un monitor attivo
        self.context["conversation"].extend([{"role": "user", "content": message},
                                             {"role": "assistant", "content": result["assistant_message"]}])
        return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true", help="Una richiesta backend JSON su stdin")
    parser.add_argument("--locale", choices=["it", "en"], default="it")
    parser.add_argument("--quiet", action="store_true", help="Non stampare il JSON dopo ogni risposta")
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
                print("… sto elaborando (con richieste lunghe può servire più di un minuto)", file=sys.stderr, flush=True)
                result = chat.send(message)
                print(result["assistant_message"])
                if not args.quiet:
                    print(json.dumps(result, indent=2, ensure_ascii=False))
            except (RuntimeError, ValueError) as error:
                print(error, file=sys.stderr)


if __name__ == "__main__":
    try:
        main()
    except (KeyError, TypeError, ValueError, RuntimeError) as exc:
        sys.exit(str(exc))
