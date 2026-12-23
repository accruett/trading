import { Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatTableModule } from '@angular/material/table';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';

import { apiError } from '../../../ui/api-error';
import {
  formatCandleTimeIST,
  formatCount,
  formatDateTimeIST,
  formatPaise,
} from '../../../ui/format';
import { Loading } from '../../../ui/loading';
import { PageHeader } from '../../../ui/page-header';
import { InstrumentsService } from '../../instruments/instruments.service';
import {
  Backtest,
  BacktestResult,
  BacktestTrade,
  BacktestsService,
  Strategy,
} from '../backtests.service';
import { describeParams } from '../params';

/** /research/backtests/:id: one backtest's settings and trades, with Run and Duplicate buttons. */
@Component({
  selector: 'app-backtest-detail',
  imports: [Loading, MatTableModule, PageHeader, RouterLink],
  templateUrl: './backtest-detail.html',
  styleUrl: './backtest-detail.scss',
})
export class BacktestDetail {
  private readonly svc = inject(BacktestsService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';
  private readonly backtest = signal<Backtest | undefined>(undefined);
  private readonly strategies = signal<Strategy[]>([]);
  /** Trading symbols of the universe, by instrument id. */
  private readonly symbols = signal(new Map<number, string>());
  /** Trades and stats of the last finished run; undefined until loaded. */
  private readonly result = signal<BacktestResult | undefined>(undefined);
  private tradesRequest?: Subscription;
  protected readonly error = signal('');
  protected readonly tradesError = signal('');
  protected readonly running = signal(false);
  /** The run started from this page has finished. */
  protected readonly finished = signal(false);

  /** The backtest ready to show; undefined until loaded. */
  protected readonly view = computed(() => {
    const b = this.backtest();
    if (!b) {
      return undefined;
    }
    const fields = this.strategies().find((s) => s.name === b.strategy)?.fields ?? [];
    return {
      strategy: b.strategy,
      params: describeParams(b.params, fields),
      // An instrument taken out of the universe since has no symbol here.
      instruments: b.instrument_ids.map((id) => this.symbols().get(id) ?? `#${id}`).join(', '),
      from: formatCandleTimeIST(b.from_date, true),
      to: formatCandleTimeIST(b.to_date, true),
      amount: formatPaise(b.amount_per_trade_paise),
      slippage: (b.slippage_bps / 100).toFixed(2),
      created: formatDateTimeIST(b.created_at),
    };
  });

  protected readonly columns = [
    'instrument',
    'side',
    'quantity',
    'entered',
    'entryPrice',
    'exited',
    'exitPrice',
    'charges',
    'pnl',
    'reasons',
  ];
  /** The trades ready to show; undefined until loaded. */
  protected readonly tradeRows = computed(() => this.result()?.trades.map(toRow));
  /** The run's stats ready to show; undefined until loaded or without a closed trade. */
  protected readonly stats = computed(() => {
    const s = this.result()?.stats;
    if (!s) {
      return undefined;
    }
    const money = (paise: number | null) => (paise === null ? '–' : `₹${formatPaise(paise)}`);
    return [
      { label: 'P&L after charges', value: money(s.pnl_paise), tone: toneOf(s.pnl_paise) },
      { label: 'Charges', value: money(s.charges_paise) },
      { label: 'Closed trades', value: formatCount(s.closed_trades) },
      { label: 'Still open, not counted', value: formatCount(s.open_trades) },
      { label: 'Win rate', value: `${s.win_rate_percent.toFixed(1)}%` },
      { label: 'Average win', value: money(s.average_win_paise) },
      { label: 'Average loss', value: money(s.average_loss_paise) },
      { label: 'Maximum drawdown', value: money(s.max_drawdown_paise) },
    ];
  });

  constructor() {
    this.loadTrades();
    this.svc.get(this.id).subscribe({
      next: (b) => this.backtest.set(b),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load the backtest')),
    });
    this.svc.strategies().subscribe({
      next: (list) => this.strategies.set(list),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load strategies')),
    });
    inject(InstrumentsService)
      .universe()
      .subscribe({
        next: (list) =>
          this.symbols.set(new Map(list.map((i) => [i.instrument_id, i.tradingsymbol]))),
        error: (err: unknown) => this.error.set(apiError(err, 'Failed to load instrument names')),
      });
  }

  /** Runs the backtest; leaving the page cancels the request, which stops the run. */
  protected run(): void {
    this.running.set(true);
    this.finished.set(false);
    this.error.set('');
    this.svc
      .run(this.id)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: () => {
          this.running.set(false);
          this.finished.set(true);
          this.loadTrades();
        },
        error: (err: unknown) => {
          this.running.set(false);
          this.error.set(apiError(err, 'The backtest failed'));
        },
      });
  }

  /** Loads the trades afresh, dropping the ones shown and any older request. */
  private loadTrades(): void {
    this.tradesRequest?.unsubscribe();
    this.result.set(undefined);
    this.tradesError.set('');
    this.tradesRequest = this.svc
      .trades(this.id)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (r) => this.result.set(r),
        error: (err: unknown) => this.tradesError.set(apiError(err, 'Failed to load the trades')),
      });
  }
}

/** Paise as rupees, with a plus sign for a profit. */
function signedPaise(paise: number): string {
  return `${paise > 0 ? '+' : ''}${formatPaise(paise)}`;
}

/** The colour class of a profit or loss; none for zero. */
function toneOf(paise: number): string {
  return paise === 0 ? '' : paise > 0 ? 'up' : 'down';
}

/** A trade as its table row; one still open has no exit price, charges or P&L. */
function toRow(t: BacktestTrade) {
  const pnl = t.pnl_paise;
  const percent = t.pnl_percent;
  return {
    instrument: t.tradingsymbol,
    segment: t.segment,
    side: t.side,
    quantity: formatCount(t.quantity),
    entered: formatCandleTimeIST(t.entered_at, false),
    entryPrice: formatPaise(t.entry_price_paise),
    exited: t.exited_at === null ? '' : formatCandleTimeIST(t.exited_at, false),
    exitPrice: t.exit_price_paise === null ? '' : formatPaise(t.exit_price_paise),
    charges: t.charges_paise === null ? '' : formatPaise(t.charges_paise),
    pnl:
      pnl === null || percent === null
        ? ''
        : `${signedPaise(pnl)} (${pnl > 0 ? '+' : ''}${percent.toFixed(2)}%)`,
    tone: pnl === null ? '' : toneOf(pnl),
    reasons: t.exit_reason === null ? t.entry_reason : `${t.entry_reason} → ${t.exit_reason}`,
  };
}
