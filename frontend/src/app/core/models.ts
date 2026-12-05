export interface Product {
  id: string;
  name: string;
  brand: string;
  category: string;
  description: string;
  price_cents: number;
  currency: string;
  merchant: string;
  availability: string;
  rating: number;
  review_count: number;
  tags: string[];
  specs: Record<string, string>;
  product_url?: string;
  image_url?: string;
  source?: string;
  fetched_at?: string;
  match_score?: number;
  match_reason?: string;
  pros?: string[];
  cons?: string[];
  evaluation_checked?: boolean;
  purchasable?: boolean;
  requires_human_approval?: boolean;
  guardrail_violations?: string[];
}

export interface PurchaseIntent {
  id: string;
  original_message: string;
  category: string;
  keywords: string[];
  requirements: string[];
  brand?: string;
  max_price_cents: number;
  currency: string;
  status: string;
  assistant_message: string;
}

export interface Purchase {
  id: string;
  intent_id?: string;
  product_id: string;
  product_name: string;
  amount_cents: number;
  currency: string;
  status: string;
  checkout_url?: string;
  created_at: string;
}

export interface PriceWatch {
  id: string;
  product_id: string;
  product_name: string;
  current_price_cents: number;
  target_price_cents: number;
  currency: string;
  action: string;
  status: string;
  created_at: string;
  triggered_at?: string;
}

export interface NotificationItem {
  id: string;
  title: string;
  body: string;
  kind: string;
  read: boolean;
  created_at: string;
}

export interface Policy {
  currency: string;
  max_purchase_cents: number;
  approval_required_above_cents: number;
  automatic_purchases_enabled: boolean;
}

export interface IntentResult {
  intent: PurchaseIntent;
  products: Product[];
  assistant_message: string;
  recommendation_message: string;
  evaluation_status: string;
  rejected_products_report: Array<{ product_id: string; name: string; price_eur: number; reasons: string[] }>;
  ai_source: string;
  ranking_source: string;
}

export interface BillingPlan {
  id: string;
  name: string;
  description: string;
  price_cents: number;
  currency: string;
  interval: string;
  most_popular?: boolean;
  ai_shopping_assistant: string;
  features: Record<string, string | number | boolean>;
}

export interface Subscription {
  plan_id: string;
  status: string;
  cancel_at_period_end: boolean;
  current_period_end?: string;
}
