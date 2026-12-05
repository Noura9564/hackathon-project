# GhostWallet — Pricing & Unit Economics

### 1. Plans & Credit Packs

| Plan / Pack | Price | AI Searches | Cost / Search | Live Tracking | Key Features |
| :--- | :---: | :---: | :---: | :---: | :--- |
| **01 · FREE** | **€0** / mo | **15** / mo | Free | Up to **3** | Basic AI assistant, 3 comparisons, history |
| **⚡ Top-Up** *(Free)* | **€1.00** | **+25** | `€0.040` | — | Pay-as-you-go credit pack |
| **02 · PLUS** | **€4.99** / mo | **200** / mo | `€0.025` | Up to **20** | 10 comparisons, smart alerts, automation |
| **03 · PRO** | **€9.99** / mo | **500** / mo | `€0.020` | Up to **75** | Auto-purchase rules, spending limits, priority AI, reports |

---

### 2. Cost Breakdown

| Cost Layer | Component | Unit Cost | Share |
| :--- | :--- | :---: | :---: |
| **LLM (Qwen 4B–7B)** | `interpret` + `evaluate` | `€0.0004` / search | `5.9%` |
| **Search & Cache** | Shared DB + Search API fallback | `€0.0060` / search | `88.2%` |
| **Database & Logs** | State, constraints & audit logs | `€0.0004` / search | `5.9%` |
| **Total AI Research** | **1 Complete AI Search** | **`€0.0068`** *(€0.17 / 25)* | **`100%`** |
| **Price Tracking** | Periodic polling + DB | `€0.03` / item / mo | — |
| **Infra & Perks** | Server + Plus/Pro automation & reports | `€0.10 – €0.45` / user / mo | — |
| **Stripe Fee (EU)** | Payment processing | `2.5% + €0.25` / tx | — |

---

### 3. Net Margin Per User (100% Usage Stress Test)

| Tier / Scenario | Revenue | Total Cost | Net Profit | Margin |
| :--- | :---: | :---: | :---: | :---: |
| **FREE** *(15 searches, 0 top-up)* | `€0.00` | `€0.29` | **`-€0.29`** *(CAC)* | — |
| **FREE + 1st Top-Up** *(€1.00)* | `€1.00` | `€0.74` | **`+€0.26`** | **26%** |
| **FREE + Repeat Top-Up** *(€1.00)* | `€1.00` | `€0.45` | **`+€0.55`** | **55%** |
| **PLUS** *(€4.99/mo · 200 searches)* | `€4.99` | `€2.58` | **`+€2.41`** | **48%** |
| **PRO** *(€9.99/mo · 500 searches)* | `€9.99` | `€6.60` | **`+€3.39`** | **34%** |

*Bonus Upside: Optional 2%–3% affiliate links (Amazon & partner stores) add pure incremental profit (e.g. +€3.00 per €120 order) with zero dependency on checkout.*