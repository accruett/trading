import { Component, computed, inject, linkedSignal, signal } from '@angular/core';
import { MatSortModule, Sort } from '@angular/material/sort';
import { MatTableModule } from '@angular/material/table';
import { ActivatedRoute, RouterLink } from '@angular/router';

import { background } from '../../../core/progress/progress';
import { apiError } from '../../../ui/api-error';
import {
  formatCount,
  formatDateTimeIST,
  formatLogTimeIST,
  formatPaise,
  formatSignedPaise,
  toneOf,
} from '../../../ui/format';
import { Loading } from '../../../ui/loading';
import { PageHeader } from '../../../ui/page-header';
import { Polled, poll } from '../../../ui/poll';
import { sortRows } from '../../../ui/sort';
import { BacktestsService, Strategy } from '../../backtests/backtests.service';
import { describeParams } from '../../backtests/params';
import { InstrumentsService } from '../../instruments/instruments.service';
import {
  StrategyRun,
  StrategyRunTrade,
  StrategyRunTrades,
  StrategyRunsService,
} from '../strategy-runs.service';

/** /trading/runs/:id: one strategy run's settings, status and trades, kept up to date. */
@Component({
  selector: 'app-strategy-run-detail',
  imports: [Loading, MatSortModule, MatTableModule, PageHeader, RouterLink],
  templateUrl: './strategy-run-detail.html',
  styleUrl: './strategy-run-detail.scss',
})
export class StrategyRunDetail {
  private readonly svc = inject(StrategyRunsService);

  protected readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';
  protected readonly run = poll(() => this.svc.get(this.id, background()), 5_000);
  protected readonly trades = poll(() => this.svc.trades(this.id), 5_000);
  /** The last ones loaded, kept when a poll fails; undefined until the first. */
  private readonly lastRun = linkedSignal<Polled<StrategyRun> | undefined, StrategyRun | undefined>(
    {
      source: this.run,
      computation: (r, prev) => r?.data ?? prev?.value,
    },
  );
  private readonly lastTrades = linkedSignal<
    Polled<StrategyRunTrades> | undefined,
    StrategyRunTrades | undefined
  >({
    source: this.trades,
    computation: (r, prev) => r?.data ?? prev?.value,
  });
  private readonly strategies = signal<Strategy[]>([]);
  /** Trading symbols of the universe, by instrument id. */
  private readonly symbols = signal(new Map<number, string>());
  protected readonly error = signal('');

  /** The run ready to show; undefined until loaded. */
  protected readonly view = computed(() => {
    const r = this.lastRun();
    if (!r) {
      return undefined;
    }
    const fields = this.strategies().find((s) => s.name === r.strategy)?.fields ?? [];
    return {
      strategy: r.strategy,
      mode: r.mode,
      status: r.status,
      stopped: r.stopped_at === null ? '' : formatDateTimeIST(r.stopped_at),
      params: describeParams(r.params, fields),
      // An instrument taken out of the universe since has no symbol here.
      instruments: r.instrument_ids.map((id) => this.symbols().get(id) ?? `#${id}`).join(', '),
      amount: formatPaise(r.amount_per_trade_paise),
      slippage: r.slippage_bps === null ? '' : (r.slippage_bps / 100).toFixed(2),
      maxTrades: formatCount(r.max_trades_per_day),
      maxTotal: formatPaise(r.max_total_amount_paise),
      created: formatDateTimeIST(r.created_at),
    };
  });

  protected readonly columns = [
    'instrument',
    'side',
    'quantity',
    'signal',
    'entered',
    'entryPrice',
    'stop',
    'exited',
    'exitPrice',
    'charges',
    'pnl',
    'reasons',
  ];
  /** Newest first until a header is clicked. */
  protected readonly sort = signal<Sort>({ active: '', direction: '' });
  /** The trades ready to show; undefined until loaded. */
  protected readonly tradeRows = computed(() => {
    const trades = this.lastTrades()?.trades;
    return trades && sortRows(trades, this.sort(), tradeSortKey).map(toRow);
  });

  /** How the closed trades did; undefined until loaded. */
  protected readonly totals = computed(() => {
    const t = this.lastTrades()?.totals;
    return (
      t && [
        {
          label: 'P&L after charges',
          value: `₹${formatPaise(t.pnl_paise)}`,
          tone: toneOf(t.pnl_paise),
        },
        { label: 'Charges', value: `₹${formatPaise(t.charges_paise)}` },
        { label: 'Closed trades', value: formatCount(t.closed_trades) },
        { label: 'Still open, not counted', value: formatCount(t.open_trades) },
      ]
    );
  });

  /** Keeps a row in place when a poll brings the same trade again. */
  protected readonly trackById = (_: number, r: { id: number }): number => r.id;

  constructor() {
    inject(BacktestsService)
      .strategies()
      .subscribe({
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
}

/** What a trade sorts by. One still open counts as the last to exit, and the lowest elsewhere. */
function tradeSortKey(t: StrategyRunTrade, column: string): string | number {
  switch (column) {
    case 'side':
      return t.side;
    case 'quantity':
      return t.quantity;
    case 'signal':
      return Date.parse(t.signal_at);
    case 'entered':
      return Date.parse(t.entered_at);
    case 'entryPrice':
      return t.entry_price_paise;
    case 'stop':
      return t.stop_paise;
    case 'exited':
      return t.exited_at === null ? Number.MAX_VALUE : Date.parse(t.exited_at);
    case 'exitPrice':
      return t.exit_price_paise ?? -Number.MAX_VALUE;
    case 'charges':
      return t.charges_paise ?? -Number.MAX_VALUE;
    case 'pnl':
      return t.pnl_paise ?? -Number.MAX_VALUE;
    default:
      return t.tradingsymbol;
  }
}

/** A trade as its table row; one still open has no exit, charges or P&L. Times match those in the log. */
function toRow(t: StrategyRunTrade) {
  const pnl = t.pnl_paise;
  const percent = t.pnl_percent;
  return {
    id: t.id,
    instrument: t.tradingsymbol,
    segment: t.segment,
    side: t.side,
    quantity: formatCount(t.quantity),
    signal: formatLogTimeIST(t.signal_at),
    entered: formatLogTimeIST(t.entered_at),
    entryPrice: formatPaise(t.entry_price_paise),
    stop: t.stop_paise === 0 ? '–' : formatPaise(t.stop_paise),
    exited: t.exited_at === null ? '' : formatLogTimeIST(t.exited_at),
    exitPrice: t.exit_price_paise === null ? '' : formatPaise(t.exit_price_paise),
    charges: t.charges_paise === null ? '' : formatPaise(t.charges_paise),
    pnl:
      pnl === null || percent === null
        ? ''
        : `${formatSignedPaise(pnl)} (${pnl > 0 ? '+' : ''}${percent.toFixed(2)}%)`,
    tone: pnl === null ? '' : toneOf(pnl),
    reasons: t.exit_reason === null ? t.entry_reason : `${t.entry_reason} → ${t.exit_reason}`,
  };
}
