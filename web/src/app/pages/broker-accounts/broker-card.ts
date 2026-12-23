import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, effect, inject, input, output, signal, viewChild } from '@angular/core';
import { FormBuilder, FormGroupDirective, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { Observable } from 'rxjs';

import { apiError } from '../../ui/api-error';
import { Feedback } from '../../ui/feedback';
import { BrokerAccount, BrokerAccountsService, BrokerSession } from './broker-accounts.service';

/**
 * One broker's card: API key (pre-filled), secret (always empty), Save and Delete,
 * whether it is the market-data account, then the connection state with
 * Connect / Disconnect once credentials are saved.
 */
@Component({
  selector: 'app-broker-card',
  imports: [ReactiveFormsModule, DatePipe, MatFormFieldModule, MatInputModule],
  templateUrl: './broker-card.html',
  styleUrl: './broker-card.scss',
})
export class BrokerCard {
  private readonly svc = inject(BrokerAccountsService);
  private readonly feedback = inject(Feedback);

  readonly broker = input.required<string>();
  readonly account = input<BrokerAccount | undefined>();
  readonly session = input<BrokerSession | undefined>();
  /** Emitted after a save, delete, market-data choice or disconnect so the page can reload. */
  readonly changed = output();

  protected readonly form = inject(FormBuilder).nonNullable.group({
    apiKey: ['', Validators.required],
    apiSecret: ['', Validators.required],
  });
  private readonly formDirective = viewChild.required(FormGroupDirective);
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
    if (this.form.invalid) {
      return; // the fields say what is missing
    }
    const { apiKey, apiSecret } = this.form.getRawValue();
    this.run(
      this.svc.save(this.broker(), apiKey.trim(), apiSecret.trim()),
      `Saved the ${this.broker()} credentials.`,
      'Save failed',
    );
  }

  remove(): void {
    this.feedback
      .confirm({
        title: `Delete the ${this.broker()} credentials?`,
        text: 'You need the API key and secret again to reconnect.',
        action: 'Delete',
        danger: true,
      })
      .subscribe(() =>
        this.run(
          this.svc.remove(this.broker()),
          `Deleted the ${this.broker()} credentials.`,
          'Delete failed',
        ),
      );
  }

  useForMarketData(): void {
    this.feedback
      .confirm({
        title: `Stream live ticks from this ${this.broker()} account?`,
        text: 'It replaces the account used now.',
        action: 'Use this account',
      })
      .subscribe(() =>
        this.run(
          this.svc.useForMarketData(this.broker()),
          `Live ticks come from this ${this.broker()} account from the ticker's next connect.`,
          'Could not set the market data account',
        ),
      );
  }

  disconnect(): void {
    this.feedback
      .confirm({
        title: `Disconnect from ${this.broker()}?`,
        text: 'You have to log in to the broker again to reconnect. The credentials stay saved.',
        action: 'Disconnect',
        danger: true,
      })
      .subscribe(() =>
        this.run(
          this.svc.disconnect(this.broker()),
          `Disconnected from ${this.broker()}.`,
          'Disconnect failed',
        ),
      );
  }

  private run(call: Observable<void>, done: string, fallback: string): void {
    this.busy.set(true);
    this.error.set('');
    call.subscribe({
      next: () => {
        this.busy.set(false);
        // resetForm also forgets the submit, so the emptied secret doesn't show as missing.
        this.formDirective().resetForm({ ...this.form.getRawValue(), apiSecret: '' });
        this.feedback.success(done);
        this.changed.emit();
      },
      error: (err: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(apiError(err, fallback));
      },
    });
  }
}
