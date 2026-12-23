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
import { MatDatepickerModule } from '@angular/material/datepicker';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import { apiError } from '../../../ui/api-error';
import { DATE_PICKER_PROVIDERS, fromDay, toDay } from '../../../ui/date-picker';
import { Loading } from '../../../ui/loading';
import { PageHeader } from '../../../ui/page-header';
import { InstrumentsService, UniverseInstrument } from '../../instruments/instruments.service';
import {
  Backtest,
  BacktestsService,
  NewBacktest,
  RUN_ON_OPEN,
  Strategy,
} from '../backtests.service';

/**
 * /research/backtests/new: saves a new backtest. The strategy itself says
 * which params it needs (its fields), so this form knows no strategy. With
 * ?from=<id> (Duplicate) it starts with that backtest's settings;
 * /research/backtests/:id/edit does too, and saves over them.
 */
@Component({
  selector: 'app-backtest-form',
  imports: [
    Loading,
    MatDatepickerModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
    PageHeader,
    RouterLink,
  ],
  providers: DATE_PICKER_PROVIDERS,
  templateUrl: './backtest-form.html',
  styleUrl: './backtest-form.scss',
})
export class BacktestForm {
  private readonly svc = inject(BacktestsService);
  private readonly router = inject(Router);
  private readonly injector = inject(Injector);
  private readonly destroyRef = inject(DestroyRef);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  private readonly route = inject(ActivatedRoute).snapshot;
  /** Id of the backtest to change; null when saving a new one. */
  protected readonly editId = this.route.paramMap.get('id');
  /** Id of the backtest to start from, changed or duplicated; null for an empty form. */
  private readonly from = this.editId ?? this.route.queryParamMap.get('from');
  /** Where Cancel goes. */
  protected readonly back =
    this.from === null ? '/research/backtests' : `/research/backtests/${this.from}`;
  /** The backtest to start from, once loaded. */
  private readonly source = signal<Backtest | undefined>(undefined);
  /** undefined until loaded, like universe */
  protected readonly strategies = signal<Strategy[] | undefined>(undefined);
  protected readonly universe = signal<UniverseInstrument[] | undefined>(undefined);
  /** What a backtest can buy and sell: the universe without its indices. */
  protected readonly tradable = computed(() =>
    this.universe()?.filter((i) => i.instrument_type !== 'INDEX'),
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
  /** The saved instruments, without those the API refuses: an index, or no longer in the universe. */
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
  /** The days the form starts with: the saved ones or none. */
  protected readonly startFrom = computed(() => dayOrNull(this.source()?.from_date));
  protected readonly startTo = computed(() => dayOrNull(this.source()?.to_date));
  /** The picked days; null while empty or not a date. */
  protected readonly fromDate = linkedSignal(() => this.startFrom());
  protected readonly toDate = linkedSignal(() => this.startTo());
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

  /** What to fix before saving, by field; the API checks whether the values make sense. */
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
    if (!this.fromDate()) {
      p['from'] = 'Pick a day';
    }
    if (!this.toDate()) {
      p['to'] = 'Pick a day';
    }
    return p;
  });
  /** Save was pressed with something missing: from then on the fields say what. */
  private readonly tried = signal(false);
  protected readonly shown = computed(() => (this.tried() ? this.problems() : {}));

  constructor() {
    if (this.from !== null) {
      this.svc.get(this.from).subscribe({
        next: (b) => this.source.set(b),
        error: (err: unknown) => this.error.set(apiError(err, 'Failed to load the saved backtest')),
      });
    }
    this.svc.strategies().subscribe({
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

  /** Saves and opens the backtest's page, which starts the run when run is true. */
  protected save(run: boolean): void {
    const from = this.fromDate();
    const to = this.toDate();
    if (this.busy()) {
      return;
    }
    if (Object.keys(this.problems()).length > 0 || !from || !to) {
      this.tried.set(true);
      afterNextRender(() => this.focusFirstProblem(), { injector: this.injector });
      return;
    }
    this.busy.set(true);
    this.error.set('');
    const settings: NewBacktest = {
      strategy: this.strategy(),
      params: this.params(),
      instrument_ids: this.instrumentIds(),
      from_date: toDay(from),
      to_date: toDay(to),
      amount_per_trade_paise: Math.round(this.amount() * 100),
      slippage_bps: Math.round(this.slippage() * 100),
    };
    const saved =
      this.editId === null ? this.svc.create(settings) : this.svc.update(this.editId, settings);
    saved.subscribe({
      next: (b) => {
        if (this.destroyRef.destroyed) {
          return; // the user has gone to another page meanwhile
        }
        void this.router.navigateByUrl(
          `/research/backtests/${b.id}`,
          run ? { info: RUN_ON_OPEN } : {},
        );
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(apiError(err, 'Failed to save the backtest'));
      },
    });
  }

  private focusFirstProblem(): void {
    this.host.nativeElement
      .querySelector<HTMLElement>('.invalid input, .invalid mat-select')
      ?.focus();
  }
}

/** A saved day as the picker's date; null without one. */
function dayOrNull(day: string | undefined): Date | null {
  return day ? fromDay(day) : null;
}
