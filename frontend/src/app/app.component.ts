import { CommonModule } from '@angular/common';
import { Component, OnInit, inject } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpErrorResponse } from '@angular/common/http';
import { ApiService } from './core/api.service';
import { NotificationItem, Policy, PriceWatch, Product, Purchase, PurchaseIntent } from './core/models';

type View = 'discover' | 'watches' | 'purchases' | 'activity';

@Component({
  selector: 'gb-root',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './app.component.html',
  styleUrl: './app.component.scss',
})
export class AppComponent implements OnInit {
  private readonly api = inject(ApiService);

  view: View = 'discover';
  query = '';
  intent: PurchaseIntent | null = null;
  products: Product[] = [];
  purchases: Purchase[] = [];
  watches: PriceWatch[] = [];
  notifications: NotificationItem[] = [];
  policy: Policy | null = null;
  selectedProduct: Product | null = null;
  watchProduct: Product | null = null;
  watchTarget = '';
  busy = false;
  actionBusyId = '';
  error = '';
  success = '';
  aiSource = '';

  ngOnInit(): void {
    this.loadOverview();
    const checkout = new URLSearchParams(window.location.search).get('checkout');
    if (checkout === 'success') {
      this.success = 'Checkout completed. Payment confirmation will appear after Stripe sends its verified webhook.';
    } else if (checkout === 'cancelled') {
      this.error = 'Checkout was cancelled. No payment was confirmed.';
    }
  }

  get approvalQueue(): Purchase[] {
    return this.purchases.filter((purchase) => purchase.status === 'awaiting_approval');
  }

  get activeWatches(): PriceWatch[] {
    return this.watches.filter((watch) => watch.status === 'active');
  }

  get pageTitle(): string {
    const titles: Record<View, string> = {
      discover: 'Discover', watches: 'Price watch', purchases: 'My purchases', activity: 'Activity',
    };
    return titles[this.view];
  }

  loadOverview(): void {
    this.api.getPurchases().subscribe({ next: (res) => this.purchases = res.purchases, error: () => undefined });
    this.api.getPriceWatches().subscribe({ next: (res) => this.watches = res.price_watches, error: () => undefined });
    this.api.getNotifications().subscribe({ next: (res) => this.notifications = res.notifications, error: () => undefined });
    this.api.getPolicy().subscribe({ next: (res) => this.policy = res, error: () => undefined });
  }

  navigate(view: View): void {
    this.view = view;
    this.error = '';
    this.success = '';
    if (view === 'purchases') this.refreshPurchases();
    if (view === 'watches') this.refreshWatches();
    if (view === 'activity') this.refreshNotifications();
  }

  startNewSearch(): void {
    this.intent = null;
    this.products = [];
    this.query = '';
    this.error = '';
    this.success = '';
    this.view = 'discover';
  }

  search(): void {
    const message = this.query.trim();
    if (!message || this.busy) return;
    this.busy = true;
    this.error = '';
    this.success = '';
    const request = this.intent
      ? this.api.refineIntent(this.intent.id, message)
      : this.api.createIntent(message);
    request.subscribe({
      next: (result) => {
        this.intent = result.intent;
        this.products = result.products;
        this.aiSource = result.ai_source;
        this.query = '';
        this.busy = false;
        if (result.products.length === 0) this.success = 'No products matched every hard filter. Try relaxing the budget or brand requirement.';
      },
      error: (err: unknown) => {
        this.busy = false;
        this.error = this.errorMessage(err, 'Could not search the catalog. Is the Go API running?');
      },
    });
  }

  refineWith(text: string): void {
    this.query = text;
    this.search();
  }

  openProduct(product: Product): void {
    this.selectedProduct = product;
  }

  closeProduct(): void {
    this.selectedProduct = null;
  }

  buy(product: Product): void {
    if (this.busy) return;
    this.busy = true;
    this.error = '';
    this.api.createPurchase(product.id, this.intent?.id).subscribe({
      next: (result) => {
        this.busy = false;
        this.selectedProduct = null;
        this.refreshPurchases();
        if (result.checkout_url) {
          window.location.assign(result.checkout_url);
        } else {
          this.navigate('purchases');
          this.success = result.message;
        }
      },
      error: (err: unknown) => {
        this.busy = false;
        this.error = this.errorMessage(err, 'Could not start checkout.');
        this.selectedProduct = null;
      },
    });
  }

  approve(purchase: Purchase): void {
    this.actionBusyId = purchase.id;
    this.error = '';
    this.api.approvePurchase(purchase.id).subscribe({
      next: (result) => {
        this.actionBusyId = '';
        if (result.checkout_url) window.location.assign(result.checkout_url);
        else this.refreshPurchases();
      },
      error: (err: unknown) => {
        this.actionBusyId = '';
        this.error = this.errorMessage(err, 'Could not approve this purchase.');
      },
    });
  }

  openWatch(product: Product): void {
    this.watchProduct = product;
    this.watchTarget = (product.price_cents / 100 * 0.9).toFixed(2);
    this.selectedProduct = null;
  }

  createWatch(): void {
    if (!this.watchProduct) return;
    const targetCents = Math.round(Number(this.watchTarget.replace(',', '.')) * 100);
    if (!Number.isFinite(targetCents) || targetCents <= 0) {
      this.error = 'Enter a valid target price.';
      return;
    }
    this.actionBusyId = this.watchProduct.id;
    this.api.createPriceWatch(this.watchProduct.id, targetCents).subscribe({
      next: (result) => {
        this.actionBusyId = '';
        this.watchProduct = null;
        this.watches = [result.price_watch, ...this.watches.filter((item) => item.id !== result.price_watch.id)];
        this.navigate('watches');
        this.success = result.message;
      },
      error: (err: unknown) => {
        this.actionBusyId = '';
        this.error = this.errorMessage(err, 'Could not create price watch.');
      },
    });
  }

  checkWatch(watch: PriceWatch): void {
    this.actionBusyId = watch.id;
    this.api.checkPriceWatch(watch.id).subscribe({
      next: (result) => {
        this.actionBusyId = '';
        this.watches = this.watches.map((item) => item.id === watch.id ? result.price_watch : item);
        if (result.triggered) this.success = 'Your target was reached. A notification has been created.';
        this.refreshNotifications();
      },
      error: (err: unknown) => {
        this.actionBusyId = '';
        this.error = this.errorMessage(err, 'Could not check this price watch.');
      },
    });
  }

  removeWatch(watch: PriceWatch): void {
    this.actionBusyId = watch.id;
    this.api.deletePriceWatch(watch.id).subscribe({
      next: () => {
        this.actionBusyId = '';
        this.watches = this.watches.filter((item) => item.id !== watch.id);
      },
      error: (err: unknown) => {
        this.actionBusyId = '';
        this.error = this.errorMessage(err, 'Could not remove price watch.');
      },
    });
  }

  refreshPurchases(): void {
    this.api.getPurchases().subscribe({ next: (res) => this.purchases = res.purchases, error: () => undefined });
  }

  refreshWatches(): void {
    this.api.getPriceWatches().subscribe({ next: (res) => this.watches = res.price_watches, error: () => undefined });
  }

  refreshNotifications(): void {
    this.api.getNotifications().subscribe({ next: (res) => this.notifications = res.notifications, error: () => undefined });
  }

  productIcon(product: Product): string {
    const category = product.category.toLowerCase();
    if (category.includes('headphone')) return '◖))';
    if (category.includes('laptop')) return '▱';
    if (category.includes('vacuum')) return '◉';
    if (category.includes('watch')) return '◷';
    if (category.includes('coffee')) return '☕';
    return '✳';
  }

  availabilityLabel(value: string): string {
    return value === 'in_stock' ? 'In stock' : value === 'limited' ? 'Limited availability' : 'Availability unknown';
  }

  statusLabel(value: string): string {
    return value.replaceAll('_', ' ').replace(/\b\w/g, (letter) => letter.toUpperCase());
  }

  watchProgress(watch: PriceWatch): number {
    if (!watch.current_price_cents) return 0;
    return Math.max(0, Math.min(100, (watch.target_price_cents / watch.current_price_cents) * 100));
  }

  money(cents: number, currency = 'EUR'): string {
    return new Intl.NumberFormat('en-IE', { style: 'currency', currency }).format(cents / 100);
  }

  private errorMessage(error: unknown, fallback: string): string {
    if (error instanceof HttpErrorResponse) {
      const message = error.error?.error;
      return typeof message === 'string' ? message : `${fallback} (HTTP ${error.status || 'network error'})`;
    }
    return fallback;
  }
}
