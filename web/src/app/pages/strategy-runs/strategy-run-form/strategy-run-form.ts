import {
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  linkedSignal,
  signal,
} from '@angular/core';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import { apiError } from '../../../ui/api-error';
import { Loading } from '../../../ui/loading';
import { PageHeader } from '../../../ui/page-header';
import { BacktestsService, Strategy } from '../../backtests/backtests.service';
import { InstrumentsService, UniverseInstrument } from '../../instruments/instruments.service';
import { StrategyRun, StrategyRunsService } from '../strategy-runs.service';

/**
 * /trading/runs/new: creates a paper run. The strategy itself says which
 * params it needs (its fields), so this form knows no strategy. With
 * ?from=<id> (Duplicate) it starts with that run's settings.
 */
@Component({
  selector: 'app-strategy-run-form',
  imports: [Loading, MatFormFieldModule, MatInputModule, MatSelectModule, PageHeader, RouterLink],
  templateUrl: './strategy-run-form.html',
  styleUrl: './strategy-run-form.scss',
})
export class StrategyRunForm {
  private readonly svc = inject(StrategyRunsService);
  private readonly router = inject(Router);
  private readonly injector = inject(Injector);
  private readonly destroyRef = inject(DestroyRef);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  /** Id of the run to duplicate; null for an empty form. */
  private readonly from = inject(ActivatedRoute).snapshot.queryParamMap.get('from');
  /** The run to duplicate, once loaded. */
  private readonly source = signal<StrategyRun | undefined>(undefined);
  /** undefined until loaded, like universe */
  protected readonly strategies = signal<Strategy[] | undefined>(undefined);
  protected readonly universe = signal<UniverseInstrument[] | undefined>(undefined);
  /** What a run can trade: the universe without indices and stocks the broker no longer lists, which get no live prices. */
  protected readonly tradable = computed(() =>
    this.universe()?.filter((i) => i.instrument_type !== 'INDEX' && i.listed),
  );
  /** The form waits for everything, so nothing typed is overwritten by a late answer. */
  protected readonly ready = computed(
    () => !!this.strategies() && !!this.universe() && (this.from === null || !!this.source()),
  );
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  /** Name of the chosen strategy; the saved or first one until the user picks. */
  protected readonly strategy = linkedSignal(
    () => this.source()?.strategy ?? this.strategies()?.[0]?.name ?? '',
  );
  protected readonly fields = computed(
    () => this.strategies()?.find((s) => s.name === this.strategy())?.fields ?? [],
  );
  /** What each field starts with, by name: the saved value or the default. */
  protected readonly startParams = computed<Record<string, unknown>>(() => {
    const source = this.source();
    const saved = source?.strategy === this.strategy() ? source.params : {};
    return Object.fromEntries(this.fields().map((f) => [f.name, saved[f.name] ?? f.default]));
  });
  /** Value of each field by name; starts over when the strategy changes. */
  protected readonly params = linkedSignal(() => this.startParams());
  /** The saved instruments, without those a run cannot trade (see tradable). */
  protected readonly instrumentIds = linkedSignal<number[]>(() =>
    (this.source()?.instrument_ids ?? []).filter((id) =>
      this.tradable()?.some((i) => i.instrument_id === id),
    ),
  );
  /** How many saved instruments were left out. */
  protected readonly leftOut = computed(() => {
    const ids = this.source()?.instrument_ids ?? [];
    return ids.filter((id) => !this.tradable()?.some((i) => i.instrument_id === id)).length;
  });
  /** Rupees the form starts with: the saved amount or 1,00,000. */
  protected readonly startAmount = computed(
    () => (this.source()?.amount_per_trade_paise ?? 10_000_000) / 100,
  );
  /** Rupees put into each trade; NaN while the input is empty. */
  protected readonly amount = linkedSignal(() => this.startAmount());
  /** Slippage in percent the form starts with: the saved one or 0.05. */
  protected readonly startSlippage = computed(() => (this.source()?.slippage_bps ?? 5) / 100);
  /** Slippage in percent; NaN while the input is empty. */
  protected readonly slippage = linkedSignal(() => this.startSlippage());
  /** Trades per day the form starts with: the saved limit or 10. */
  protected readonly startMaxTrades = computed(() => this.source()?.max_trades_per_day ?? 10);
  /** Trades the run may open in a day; NaN while the input is empty. */
  protected readonly maxTrades = linkedSignal(() => this.startMaxTrades());
  /** Rupees in open trades the form starts with: the saved limit or 5,00,000. */
  protected readonly startMaxTotal = computed(
    () => (this.source()?.max_total_amount_paise ?? 50_000_000) / 100,
  );
  /** Rupees the run may have in open trades at once; NaN while the input is empty. */
  protected readonly maxTotal = linkedSignal(() => this.startMaxTotal());

  /** What to fix before creating, by field; the API checks whether the values make sense. */
  private readonly problems = computed(() => {
    const p: Record<string, string> = {};
    if (this.strategy() === '') {
      p['strategy'] = 'Pick a strategy';
    }
    for (const f of this.fields()) {
      if (f.type === 'number' && !Number.isInteger(this.params()[f.name])) {
        p[`param ${f.name}`] = 'Enter a whole number';
      }
    }
    if (this.instrumentIds().length === 0) {
      p['instruments'] = 'Pick at least one instrument';
    }
    if (!(this.amount() > 0)) {
      p['amount'] = 'Enter an amount above 0';
    }
    if (!(this.slippage() >= 0)) {
      p['slippage'] = 'Enter 0 or more';
    }
    if (!(Number.isInteger(this.maxTrades()) && this.maxTrades() > 0)) {
      p['maxTrades'] = 'Enter a whole number above 0';
    }
    if (!(this.maxTotal() > 0)) {
      p['maxTotal'] = 'Enter an amount above 0';
    } else if (this.maxTotal() < this.amount()) {
      p['maxTotal'] = 'Enter at least the amount per trade';
    }
    return p;
  });
  /** Create was pressed with something missing: from then on the fields say what. */
  private readonly tried = signal(false);
  protected readonly shown = computed(() => (this.tried() ? this.problems() : {}));

  constructor() {
    if (this.from !== null) {
      this.svc.get(this.from).subscribe({
        next: (r) => this.source.set(r),
        error: (err: unknown) =>
          this.error.set(apiError(err, 'Failed to load the run to duplicate')),
      });
    }
    inject(BacktestsService)
      .strategies()
      .subscribe({
        next: (list) => this.strategies.set(list),
        error: (err: unknown) => this.error.set(apiError(err, 'Failed to load strategies')),
      });
    inject(InstrumentsService)
      .universe()
      .subscribe({
        next: (list) => this.universe.set(list),
        error: (err: unknown) => this.error.set(apiError(err, 'Failed to load the universe')),
      });
  }

  protected setParam(name: string, value: unknown): void {
    this.params.update((p) => ({ ...p, [name]: value }));
  }

  /** A number input's value; NaN when it is empty. */
  protected number(e: Event): number {
    return (e.target as HTMLInputElement).valueAsNumber;
  }

  /** Creates the run and goes back to the list. */
  protected save(): void {
    if (this.busy()) {
      return;
    }
    if (Object.keys(this.problems()).length > 0) {
      this.tried.set(true);
      afterNextRender(() => this.focusFirstProblem(), { injector: this.injector });
      return;
    }
    this.busy.set(true);
    this.error.set('');
    this.svc
      .create({
        strategy: this.strategy(),
        mode: 'paper',
        params: this.params(),
        instrument_ids: this.instrumentIds(),
        amount_per_trade_paise: Math.round(this.amount() * 100),
        slippage_bps: Math.round(this.slippage() * 100),
        max_trades_per_day: this.maxTrades(),
        max_total_amount_paise: Math.round(this.maxTotal() * 100),
      })
      .subscribe({
        next: () => {
          if (!this.destroyRef.destroyed) {
            void this.router.navigateByUrl('/trading/runs');
          }
        },
        error: (err: unknown) => {
          this.busy.set(false);
          this.error.set(apiError(err, 'Failed to create the run'));
        },
      });
  }

  private focusFirstProblem(): void {
    this.host.nativeElement
      .querySelector<HTMLElement>('.invalid input, .invalid mat-select')
      ?.focus();
  }
}
