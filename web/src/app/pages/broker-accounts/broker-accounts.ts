import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, OnInit, computed, effect, inject, input, output, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { Observable } from 'rxjs';

import {
  BrokerAccount,
  BrokerAccountList,
  BrokerAccountsService,
  BrokerSession,
} from './broker-accounts.service';

/** Pulls the API's {"error": "..."} message out of an HTTP error. */
function apiError(err: HttpErrorResponse, fallback: string): string {
  return (err.error as { error?: string } | null)?.error ?? fallback;
}

/** Messages for the ?session= result the server redirects back with after a broker login. */
const loginMessages: Record<string, { text: (broker: string) => string; error: boolean }> = {
  ok: { text: (b) => `Connected to ${b}.`, error: false },
  failed: { text: (b) => `Login to ${b} failed. Try again.`, error: true },
  no_credentials: { text: (b) => `Save your ${b} API credentials before logging in.`, error: true },
  unavailable: { text: (b) => `Login to ${b} isn't available yet.`, error: true },
  logged_out: {
    text: (b) => `Your session ended during the ${b} login. Connect again.`,
    error: true,
  },
};

/**
 * One broker's card: API key (pre-filled), secret (always empty), Save and Delete,
 * then the connection state with Connect / Disconnect once credentials are saved.
 */
@Component({
  selector: 'app-broker-card',
  imports: [ReactiveFormsModule, DatePipe],
  template: `
    <form class="card" [formGroup]="form" (ngSubmit)="save()">
      <h2>{{ broker() }}</h2>
      @if (!supported()) {
        <p class="muted">No longer supported; you can only delete it.</p>
      } @else {
        <label>
          API key
          <input type="text" formControlName="apiKey" autocomplete="off" />
        </label>
        <label>
          API secret
          <input
            type="password"
            formControlName="apiSecret"
            autocomplete="new-password"
            [placeholder]="account()?.secret_set ? 'Enter a new secret to replace it' : ''"
          />
        </label>
      }
      @if (account(); as a) {
        <p class="muted">
          Secret saved · updated {{ a.updated_at | date: 'dd MMM yyyy, HH:mm' : '+0530' }} IST
        </p>
      }
      @if (account() && session(); as s) {
        <div class="connection">
          <p>
            <span class="badge" [class]="s.state">{{ stateLabel[s.state] }}</span>
            @if (s.state === 'stale') {
              <span class="muted">
                as {{ s.account_id }}{{ s.account_name ? ' (' + s.account_name + ')' : '' }} ·
                issued for your previous API key
              </span>
            } @else if (s.state !== 'disconnected') {
              <span class="muted">
                as {{ s.account_id }}{{ s.account_name ? ' (' + s.account_name + ')' : '' }} ·
                {{ s.state === 'expired' ? 'expired' : 'expires' }}
                {{ s.expires_at | date: 'dd MMM yyyy, HH:mm' : '+0530' }} IST
              </span>
            }
          </p>
          <div class="actions">
            @if (s.state !== 'connected') {
              @if (s.login_available) {
                <a class="button" [href]="loginUrl()">
                  {{ s.state === 'disconnected' ? 'Connect' : 'Reconnect' }}
                </a>
              } @else {
                <p class="muted">Login for this broker isn't available yet.</p>
              }
            }
            @if (s.state !== 'disconnected') {
              <button type="button" class="danger" [disabled]="busy()" (click)="disconnect()">
                Disconnect
              </button>
            }
          </div>
        </div>
      }
      @if (error()) {
        <p class="error">{{ error() }}</p>
      }
      <div class="actions">
        @if (supported()) {
          <button type="submit" [disabled]="form.invalid || busy()">Save</button>
        }
        @if (account()) {
          <button type="button" class="danger" [disabled]="busy()" (click)="remove()">
            Delete
          </button>
        }
      </div>
    </form>
  `,
  styles: `
    form {
      display: flex;
      flex-direction: column;
      gap: 0.75rem;
    }
    h2 {
      margin: 0;
      font-size: 1.1rem;
      text-transform: capitalize;
    }
    .actions {
      display: flex;
      align-items: center;
      gap: 0.5rem;
    }
    .connection {
      display: flex;
      flex-direction: column;
      gap: 0.5rem;
      border-top: 1px solid var(--border);
      padding-top: 0.75rem;
    }
    .connection p {
      margin: 0;
    }
    .badge {
      display: inline-block;
      border-radius: 999px;
      padding: 0.1rem 0.6rem;
      margin-right: 0.4rem;
      font-size: 0.8rem;
      border: 1px solid var(--border);
      color: var(--muted);
    }
    .badge.connected {
      border-color: var(--accent);
      color: var(--accent);
    }
    .badge.expired,
    .badge.stale {
      border-color: var(--danger);
      color: var(--danger);
    }
    a.button {
      border: 1px solid var(--accent);
      border-radius: 6px;
      padding: 0.45rem 1rem;
      background: var(--accent);
      color: var(--accent-text);
      text-decoration: none;
    }
  `,
})
export class BrokerCard {
  private readonly svc = inject(BrokerAccountsService);

  readonly broker = input.required<string>();
  readonly supported = input(true);
  readonly account = input<BrokerAccount | undefined>();
  readonly session = input<BrokerSession | undefined>();
  /** Emitted after a save, delete or disconnect so the page can reload. */
  readonly changed = output();

  protected readonly form = inject(FormBuilder).nonNullable.group({
    apiKey: ['', Validators.required],
    apiSecret: ['', Validators.required],
  });
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly stateLabel: Record<BrokerSession['state'], string> = {
    connected: 'Connected',
    expired: 'Expired',
    stale: 'Old API key',
    disconnected: 'Not connected',
  };

  protected loginUrl(): string {
    return this.svc.loginUrl(this.broker());
  }

  constructor() {
    // Pre-fill the key whenever the saved account changes; the secret stays empty.
    effect(() => {
      this.form.reset({ apiKey: this.account()?.api_key ?? '', apiSecret: '' });
    });
  }

  save(): void {
    const { apiKey, apiSecret } = this.form.getRawValue();
    this.run(this.svc.save(this.broker(), apiKey.trim(), apiSecret.trim()), 'Save failed');
  }

  remove(): void {
    if (!confirm(`Delete the saved ${this.broker()} credentials?`)) {
      return;
    }
    this.run(this.svc.remove(this.broker()), 'Delete failed');
  }

  disconnect(): void {
    if (!confirm(`Disconnect from ${this.broker()}?`)) {
      return;
    }
    this.run(this.svc.disconnect(this.broker()), 'Disconnect failed');
  }

  private run(call: Observable<void>, fallback: string): void {
    this.busy.set(true);
    this.error.set('');
    call.subscribe({
      next: () => {
        this.busy.set(false);
        this.form.controls.apiSecret.reset('');
        this.changed.emit();
      },
      error: (err: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(apiError(err, fallback));
      },
    });
  }
}

/** /settings/brokers: one card per supported broker, plus any saved for a dropped broker. */
@Component({
  selector: 'app-broker-accounts',
  imports: [BrokerCard],
  template: `
    <h1>Broker accounts</h1>
    <p class="muted">API credentials for your own broker app. Secrets are stored encrypted.</p>
    @if (notice(); as n) {
      <p [class]="n.error ? 'error' : 'notice'">{{ n.text }}</p>
    }
    @if (error()) {
      <p class="error">{{ error() }}</p>
    }
    @if (sessionsError()) {
      <p class="error">{{ sessionsError() }}</p>
    }
    <div class="cards">
      @for (b of brokers(); track b.broker) {
        <app-broker-card
          [broker]="b.broker"
          [supported]="b.supported"
          [account]="b.account"
          [session]="b.session"
          (changed)="load()"
        />
      }
    </div>
  `,
  styles: `
    .cards {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
      gap: 1rem;
    }
    .notice {
      margin: 0 0 1rem;
    }
    .error {
      margin-bottom: 1rem;
    }
  `,
})
export class BrokerAccounts implements OnInit {
  private readonly svc = inject(BrokerAccountsService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);

  /** Loaded separately, so a failing sessions call doesn't hide the credentials. */
  private readonly accountList = signal<BrokerAccountList | undefined>(undefined);
  private readonly sessionList = signal<BrokerSession[]>([]);
  /** The raw ?session=&broker= the server redirected back with after a broker login. */
  private readonly loginResult = signal<{ result: string; broker: string | null } | undefined>(
    undefined,
  );

  protected readonly error = signal('');
  protected readonly sessionsError = signal('');

  protected readonly brokers = computed(() => {
    const list = this.accountList();
    if (!list) {
      return [];
    }
    const byBroker = new Map(list.accounts.map((a) => [a.broker, a]));
    const sessionOf = new Map(this.sessionList().map((s) => [s.broker, s]));
    const dropped = list.accounts.filter((a) => !list.supported.includes(a.broker));
    return [
      ...list.supported.map((broker) => ({
        broker,
        supported: true,
        account: byBroker.get(broker),
        session: sessionOf.get(broker),
      })),
      ...dropped.map((a) => ({
        broker: a.broker,
        supported: false,
        account: a,
        session: sessionOf.get(a.broker),
      })),
    ];
  });

  /**
   * The login result as a notice, once the supported brokers are known: ?broker= is
   * shown only if it names one of them, so a crafted link can't put its own text here.
   */
  protected readonly notice = computed(() => {
    const r = this.loginResult();
    const list = this.accountList();
    if (!r || !list) {
      return undefined;
    }
    const msg = loginMessages[r.result] ?? loginMessages['failed'];
    const name = r.broker && list.supported.includes(r.broker) ? r.broker : 'the broker';
    return { text: msg.text(name), error: msg.error };
  });

  ngOnInit(): void {
    this.takeLoginResult();
    this.load();
  }

  load(): void {
    this.svc.list().subscribe({
      next: (list) => {
        this.error.set('');
        this.accountList.set(list);
      },
      error: (err: HttpErrorResponse) => this.error.set(apiError(err, 'Failed to load accounts')),
    });
    this.svc.sessions().subscribe({
      next: ({ sessions }) => {
        this.sessionsError.set('');
        this.sessionList.set(sessions);
      },
      error: (err: HttpErrorResponse) => {
        this.sessionList.set([]);
        this.sessionsError.set(apiError(err, "Couldn't load connection status"));
      },
    });
  }

  /** Reads ?session=&broker= once, then drops them from the URL so a reload doesn't repeat it. */
  private takeLoginResult(): void {
    const params = this.route.snapshot.queryParamMap;
    const result = params.get('session');
    if (!result) {
      return;
    }
    this.loginResult.set({ result, broker: params.get('broker') });
    void this.router.navigate([], { relativeTo: this.route, queryParams: {}, replaceUrl: true });
  }
}
