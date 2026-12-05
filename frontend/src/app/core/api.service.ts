import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable } from 'rxjs';
import {
  IntentResult, NotificationItem, Policy, PriceWatch, Product, Purchase, PurchaseIntent,
  BillingPlan, Subscription,
} from './models';

@Injectable({ providedIn: 'root' })
export class ApiService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1';

  createIntent(message: string): Observable<IntentResult> {
    return this.http.post<IntentResult>(`${this.base}/intents`, { message });
  }

  refineIntent(intentId: string, message: string): Observable<IntentResult> {
    return this.http.post<IntentResult>(`${this.base}/intents/${intentId}/messages`, { message });
  }

  getProducts(): Observable<{ products: Product[]; count: number }> {
    return this.http.get<{ products: Product[]; count: number }>(`${this.base}/products`);
  }

  getPurchases(): Observable<{ purchases: Purchase[] }> {
    return this.http.get<{ purchases: Purchase[] }>(`${this.base}/purchases`);
  }

  createPurchase(productId: string, intentId?: string): Observable<{ purchase: Purchase; checkout_url?: string; message: string }> {
    return this.http.post<{ purchase: Purchase; checkout_url?: string; message: string }>(
      `${this.base}/purchases`, { product_id: productId, intent_id: intentId ?? '' },
    );
  }

  approvePurchase(id: string): Observable<{ purchase: Purchase; checkout_url: string }> {
    return this.http.post<{ purchase: Purchase; checkout_url: string }>(`${this.base}/purchases/${id}/approve`, {});
  }

  getPriceWatches(): Observable<{ price_watches: PriceWatch[] }> {
    return this.http.get<{ price_watches: PriceWatch[] }>(`${this.base}/price-watches`);
  }

  createPriceWatch(productId: string, targetPriceCents: number): Observable<{ price_watch: PriceWatch; message: string }> {
    return this.http.post<{ price_watch: PriceWatch; message: string }>(`${this.base}/price-watches`, {
      product_id: productId, target_price_cents: targetPriceCents, action: 'notify',
    });
  }

  checkPriceWatch(id: string): Observable<{ price_watch: PriceWatch; triggered: boolean }> {
    return this.http.post<{ price_watch: PriceWatch; triggered: boolean }>(`${this.base}/price-watches/${id}/check`, {});
  }

  deletePriceWatch(id: string): Observable<void> {
    return this.http.delete<void>(`${this.base}/price-watches/${id}`);
  }

  getNotifications(): Observable<{ notifications: NotificationItem[] }> {
    return this.http.get<{ notifications: NotificationItem[] }>(`${this.base}/notifications`);
  }

  markNotificationRead(id: string): Observable<void> {
    return this.http.post<void>(`${this.base}/notifications/${id}/read`, {});
  }

  getPolicy(): Observable<Policy> {
    return this.http.get<Policy>(`${this.base}/policies`);
  }

  getIntent(id: string): Observable<{ intent: PurchaseIntent; messages: Array<{ role: string; content: string }> }> {
    return this.http.get<{ intent: PurchaseIntent; messages: Array<{ role: string; content: string }> }>(`${this.base}/intents/${id}`);
  }

  getBillingPlans(): Observable<{ plans: BillingPlan[] }> {
    return this.http.get<{ plans: BillingPlan[] }>(`${this.base}/billing/plans`);
  }

  getSubscription(): Observable<Subscription> {
    return this.http.get<Subscription>(`${this.base}/billing/subscription`);
  }

  checkoutSubscription(planId: string): Observable<{ checkout_url: string }> {
    return this.http.post<{ checkout_url: string }>(`${this.base}/billing/checkout`, { plan_id: planId });
  }

  openBillingPortal(): Observable<{ portal_url: string }> {
    return this.http.post<{ portal_url: string }>(`${this.base}/billing/portal`, {});
  }
}
