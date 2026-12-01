import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, effect, inject, input, output, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { Observable } from 'rxjs';

import { apiError } from '../../ui/api-error';
import { BrokerAccount, BrokerAccountsService, BrokerSession } from './broker-accounts.service';

/**
 * One broker's card: API key (pre-filled), secret (always empty), Save and Delete,
 * whether it is the market-data account, then the connection state with
 * Connect / Disconnect once credentials are saved.
 */
@Component({
  selector: 'app-broker-card',
  imports: [ReactiveFormsModule, DatePipe],
  templateUrl: './broker-card.html',
  styleUrl: './broker-card.scss',
})
export class BrokerCard {
  private readonly svc = inject(BrokerAccountsService);

  readonly broker = input.required<string>();
  readonly account = input<BrokerAccount | undefined>();
  readonly session = input<BrokerSession | undefined>();
  /** Emitted after a save, delete, market-data choice or disconnect so the page can reload. */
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
    disconnected: 'Not connected',
  };

  protected readonly copied = signal(false);

  protected loginUrl(): string {
    return this.svc.loginUrl(this.broker());
  }

  protected callbackUrl(): string {
    return this.svc.callbackUrl(this.broker());
  }

  protected copyCallbackUrl(): void {
    void navigator.clipboard.writeText(this.callbackUrl()).then(() => this.copied.set(true));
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

  useForMarketData(): void {
    if (
      !confirm(`Stream live ticks from this ${this.broker()} account? It replaces the current one.`)
    ) {
      return;
    }
    this.run(this.svc.useForMarketData(this.broker()), 'Could not set the market data account');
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
