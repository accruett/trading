import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, OnInit, effect, inject, input, output, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { Observable } from 'rxjs';

import { BrokerAccount, BrokerAccountsService } from './broker-accounts.service';

/** Pulls the API's {"error": "..."} message out of an HTTP error. */
function apiError(err: HttpErrorResponse, fallback: string): string {
  return (err.error as { error?: string } | null)?.error ?? fallback;
}

/** One broker's card: API key (pre-filled), secret (always empty), Save and Delete. */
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
      gap: 0.5rem;
    }
  `,
})
export class BrokerCard {
  private readonly svc = inject(BrokerAccountsService);

  readonly broker = input.required<string>();
  readonly supported = input(true);
  readonly account = input<BrokerAccount | undefined>();
  /** Emitted after a save or delete so the page can reload the list. */
  readonly changed = output();

  protected readonly form = inject(FormBuilder).nonNullable.group({
    apiKey: ['', Validators.required],
    apiSecret: ['', Validators.required],
  });
  protected readonly error = signal('');
  protected readonly busy = signal(false);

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
    @if (error()) {
      <p class="error">{{ error() }}</p>
    }
    <div class="cards">
      @for (b of brokers(); track b.broker) {
        <app-broker-card
          [broker]="b.broker"
          [supported]="b.supported"
          [account]="b.account"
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
  `,
})
export class BrokerAccounts implements OnInit {
  private readonly svc = inject(BrokerAccountsService);

  protected readonly brokers = signal<
    { broker: string; supported: boolean; account?: BrokerAccount }[]
  >([]);
  protected readonly error = signal('');

  ngOnInit(): void {
    this.load();
  }

  load(): void {
    this.svc.list().subscribe({
      next: ({ supported, accounts }) => {
        this.error.set('');
        const byBroker = new Map(accounts.map((a) => [a.broker, a]));
        const dropped = accounts.filter((a) => !supported.includes(a.broker));
        this.brokers.set([
          ...supported.map((broker) => ({
            broker,
            supported: true,
            account: byBroker.get(broker),
          })),
          ...dropped.map((a) => ({ broker: a.broker, supported: false, account: a })),
        ]);
      },
      error: (err: HttpErrorResponse) => this.error.set(apiError(err, 'Failed to load accounts')),
    });
  }
}
