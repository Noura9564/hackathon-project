import { CommonModule } from '@angular/common';
import { Component, OnInit, inject } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpErrorResponse } from '@angular/common/http';
import { ApiService } from './core/api.service';
import { BillingPlan, NotificationItem, Policy, PriceWatch, Product, Purchase, PurchaseIntent, Subscription } from './core/models';

type View = 'discover' | 'watches' | 'purchases' | 'approvals' | 'activity' | 'pricing' | 'billing' | 'settings';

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
  recommendationMessage = '';
  evaluationStatus = '';
  billingPlans: BillingPlan[] = [];
  subscription: Subscription | null = null;
  billingLoading = false;
  billingError = '';
  purchaseConfirm: Product | null = null;
  selectedForComparison: string[] = [];
  sortMode = 'relevance';
  brandFilter = 'all';
  availabilityFilter = 'all';
  themeMode: 'light' | 'dark' | 'system' = 'light';
  mobileDrawerOpen = false;

  ngOnInit(): void {
    this.loadOverview();
    const path = window.location.pathname;
    if (path === '/pricing') this.view = 'pricing';
    if (path === '/settings/billing') this.view = 'billing';
    if (path === '/approvals') this.view = 'approvals';
    if (path === '/settings') this.view = 'settings';
    if (path === '/purchases') this.view = 'purchases';
    if (path === '/watches') this.view = 'watches';
    if (path === '/activity') this.view = 'activity';
    const savedTheme = localStorage.getItem('gw_theme');
    if (savedTheme === 'dark' || savedTheme === 'system') this.themeMode = savedTheme;
    this.applyTheme(this.themeMode);
    this.loadBillingPlans();
    if (this.view === 'billing') this.loadBilling();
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
      discover: 'Discover', watches: 'Price watch', purchases: 'My purchases', approvals: 'Approvals',
      activity: 'Activity', pricing: 'Plans & Pricing', billing: 'Billing', settings: 'Settings',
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
    this.mobileDrawerOpen = false;
    this.error = '';
    this.success = '';
    if (view === 'purchases') this.refreshPurchases();
    if (view === 'watches') this.refreshWatches();
    if (view === 'activity') this.refreshNotifications();
    const routes: Record<View, string> = {
      discover: '/', watches: '/watches', purchases: '/purchases', approvals: '/approvals',
      activity: '/activity', pricing: '/pricing', billing: '/settings/billing', settings: '/settings',
    };
    window.history.pushState({}, '', routes[view]);
    if (view === 'pricing' || view === 'billing') this.loadBilling();
  }

  get filteredProducts(): Product[] {
    let result = this.products.filter((product) =>
      this.brandFilter === 'all' || product.brand.toLowerCase() === this.brandFilter.toLowerCase(),
    );
    if (this.availabilityFilter === 'in_stock') {
      result = result.filter((product) => product.availability === 'in_stock');
    }
    if (this.sortMode === 'price_low') result = [...result].sort((a, b) => a.price_cents - b.price_cents);
    if (this.sortMode === 'price_high') result = [...result].sort((a, b) => b.price_cents - a.price_cents);
    if (this.sortMode === 'rating') result = [...result].sort((a, b) => b.rating - a.rating);
    return result;
  }

  get brands(): string[] {
    return [...new Set(this.products.map((product) => product.brand).filter(Boolean))];
  }

  toggleComparison(product: Product): void {
    if (this.selectedForComparison.includes(product.id)) {
      this.selectedForComparison = this.selectedForComparison.filter((id) => id !== product.id);
    } else if (this.selectedForComparison.length < 3) {
      this.selectedForComparison = [...this.selectedForComparison, product.id];
    }
  }

  comparisonProducts(): Product[] {
    return this.products.filter((product) => this.selectedForComparison.includes(product.id));
  }

  selectTopMatches(): void {
    this.selectedForComparison = this.filteredProducts.slice(0, 3).map((product) => product.id);
  }

  toggleTopMatches(): void {
    if (this.selectedForComparison.length) this.selectedForComparison = [];
    else this.selectTopMatches();
  }

  setTheme(mode: 'light' | 'dark' | 'system'): void {
    this.themeMode = mode;
    this.applyTheme(mode);
  }

  private applyTheme(mode: 'light' | 'dark' | 'system'): void {
    const dark = mode === 'dark' ||
      (mode === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches);
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem('gw_theme', mode);
  }

  startNewSearch(): void {
    this.intent = null;
    this.products = [];
    this.query = '';
    this.error = '';
    this.success = '';
    this.recommendationMessage = '';
    this.evaluationStatus = '';
    this.view = 'discover';
  }

  search(): void {
    const message = this.query.trim();
    if (!message || this.busy) return;
    this.busy = true;
    this.error = '';
    this.success = '';
    this.recommendationMessage = '';
    this.evaluationStatus = '';
    const request = this.intent
      ? this.api.refineIntent(this.intent.id, message)
      : this.api.createIntent(message);
    request.subscribe({
      next: (result) => {
        this.intent = result.intent;
        this.products = result.products;
        this.aiSource = result.ai_source;
        this.recommendationMessage = result.recommendation_message || result.assistant_message;
        this.evaluationStatus = result.evaluation_status;
        this.query = '';
        this.busy = false;
        if (result.products.length === 0 && result.intent.status === 'ready_to_search') {
          this.success = 'The live catalog returned no products for these criteria.';
        }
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
    if (!product.evaluation_checked || !product.purchasable) {
      this.error = 'This product has not passed the final AI and wallet checks.';
      return;
    }
    this.selectedProduct = null;
    this.purchaseConfirm = product;
  }

  confirmPurchase(): void {
    if (!this.purchaseConfirm || this.busy) return;
    const product = this.purchaseConfirm;
    if (this.busy) return;
    this.busy = true;
    this.error = '';
    this.api.createPurchase(product.id, this.intent?.id).subscribe({
      next: (result) => {
        this.busy = false;
        this.selectedProduct = null;
        this.purchaseConfirm = null;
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
        this.purchaseConfirm = null;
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

  loadBillingPlans(): void {
    this.api.getBillingPlans().subscribe({
      next: (result) => this.billingPlans = result.plans,
      error: () => this.billingError = 'Could not load pricing information.',
    });
  }

  loadBilling(): void {
    this.billingLoading = true;
    this.billingError = '';
    this.api.getSubscription().subscribe({
      next: (subscription) => {
        this.subscription = subscription;
        this.billingLoading = false;
      },
      error: (err: unknown) => {
        this.billingLoading = false;
        this.billingError = this.errorMessage(err, 'Sign in to manage your subscription.');
      },
    });
  }

  checkoutPlan(planId: string): void {
    if (!planId || planId === 'free') return;
    this.billingLoading = true;
    this.api.checkoutSubscription(planId).subscribe({
      next: (result) => window.location.assign(result.checkout_url),
      error: (err: unknown) => {
        this.billingLoading = false;
        this.billingError = this.errorMessage(err, 'Could not start checkout.');
      },
    });
  }

  openPortal(): void {
    this.billingLoading = true;
    this.api.openBillingPortal().subscribe({
      next: (result) => window.location.assign(result.portal_url),
      error: (err: unknown) => {
        this.billingLoading = false;
        this.billingError = this.errorMessage(err, 'Could not open the billing portal.');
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

  markNotificationRead(item: NotificationItem): void {
    if (item.read) return;
    this.api.markNotificationRead(item.id).subscribe({
      next: () => {
        this.notifications = this.notifications.map((notification) =>
          notification.id === item.id ? { ...notification, read: true } : notification,
        );
      },
      error: (err: unknown) => {
        this.error = this.errorMessage(err, 'Could not update this notification.');
      },
    });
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
