import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatSelect } from '@angular/material/select';
import { By } from '@angular/platform-browser';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { RUN_ON_OPEN } from '../backtests.service';
import { BacktestForm } from './backtest-form';

const STRATEGIES = [
  {
    name: 'macross',
    fields: [
      { name: 'Fast', label: 'Fast SMA', type: 'number', default: 9 },
      {
        name: 'Source',
        label: 'Source',
        type: 'select',
        default: 3,
        options: [
          { value: 0, label: 'Open' },
          { value: 3, label: 'Close' },
        ],
      },
    ],
  },
  { name: 'plain', fields: null },
];

/** The same symbol twice: the broker gave it a new row and no longer lists 6. 9 is an index. */
const UNIVERSE = [
  {
    instrument_id: 6,
    tradingsymbol: 'RELIANCE',
    segment: 'NSE_EQ',
    instrument_type: 'EQ',
    listed: false,
  },
  {
    instrument_id: 7,
    tradingsymbol: 'RELIANCE',
    segment: 'NSE_EQ',
    instrument_type: 'EQ',
    listed: true,
  },
  {
    instrument_id: 9,
    tradingsymbol: 'NIFTY 50',
    segment: 'NSE_INDEX',
    instrument_type: 'INDEX',
    listed: true,
  },
];

describe('BacktestForm', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<BacktestForm>;
  let el: HTMLElement;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(BacktestForm);
    el = fixture.nativeElement as HTMLElement;
    http.expectOne('/api/v1/strategies').flush({ strategies: STRATEGIES });
    http.expectOne('/api/v1/market/universe').flush({ instruments: UNIVERSE });
    fixture.detectChanges();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    http.verify();
  });

  function type(name: string, value: string): void {
    const input = el.querySelector<HTMLInputElement>(`input[name="${name}"]`)!;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }

  /** Picks in the nth select: 0 is the strategy, the last one the instruments. */
  function pick(n: number, value: unknown): void {
    const selects = fixture.debugElement.queryAll(By.directive(MatSelect));
    (selects.at(n)!.componentInstance as MatSelect).valueChange.emit(value);
    fixture.detectChanges();
  }

  const submit = () => el.querySelector<HTMLButtonElement>('button[type="submit"]')!;

  /** Presses Save and returns what the fields complain about; [] when it was sent. */
  function refused(): string[] {
    submit().click();
    fixture.detectChanges();
    const problems = [...el.querySelectorAll('.invalid mat-hint')].map((h) => h.textContent ?? '');
    const sent = http.match('/api/v1/backtests');
    expect(sent.length).toBe(problems.length === 0 ? 1 : 0);
    sent.forEach((r) => r.flush({ error: 'x' }, { status: 400, statusText: 'Bad Request' }));
    fixture.detectChanges();
    return problems;
  }

  function fill(): void {
    pick(-1, [7]);
    type('from', '1 Dec 2026');
    type('to', '12 Dec 2026');
  }

  it('draws the fields of the strategy with their defaults', () => {
    const labels = [...el.querySelectorAll('mat-label')].map((l) => l.textContent?.trim());
    expect(labels).toEqual([
      'Strategy',
      'Fast SMA',
      'Source',
      'Instruments',
      'Amount per trade (₹)',
      'Slippage per fill (%)',
      'First day',
      'Last day (included)',
    ]);
    expect(el.querySelector<HTMLInputElement>('input[name="Fast"]')?.value).toBe('9');
  });

  it('saves with typed params and opens the backtest to run it', () => {
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    fill();
    type('Fast', '12');
    type('amount', '1.15');
    type('slippage', '0.07');
    submit().click();
    const req = http.expectOne('/api/v1/backtests');
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({
      strategy: 'macross',
      params: { Fast: 12, Source: 3 },
      instrument_ids: [7],
      from_date: '2026-12-01',
      to_date: '2026-12-12',
      amount_per_trade_paise: 115,
      slippage_bps: 7,
    });
    req.flush({ id: 1 }, { status: 201, statusText: 'Created' });
    expect(navigate).toHaveBeenCalledWith('/research/backtests/1', { info: RUN_ON_OPEN });
  });

  it('opens the backtest without running it after a plain Save', () => {
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    fill();
    el.querySelector<HTMLButtonElement>('.actions button.secondary')!.click();
    http.expectOne('/api/v1/backtests').flush({ id: 1 }, { status: 201, statusText: 'Created' });
    expect(navigate).toHaveBeenCalledWith('/research/backtests/1', {});
  });

  it('stays away once the user has left while it was saving', () => {
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    fill();
    submit().click();
    fixture.destroy();
    http.expectOne('/api/v1/backtests').flush({ id: 1 }, { status: 201, statusText: 'Created' });
    expect(navigate).not.toHaveBeenCalled();
  });

  it('opens a calendar for each day and takes the picked one', () => {
    fill();
    const toggles = el.querySelectorAll<HTMLButtonElement>('mat-datepicker-toggle button');
    expect(toggles.length).toBe(2);
    toggles[0].click();
    fixture.detectChanges();
    const days = [...document.querySelectorAll<HTMLElement>('.mat-calendar-body-cell')];
    days.find((d) => d.textContent?.trim() === '3')!.click();
    fixture.detectChanges();
    expect(el.querySelector<HTMLInputElement>('input[name="from"]')?.value).toBe('3 Dec 2026');
  });

  it('takes a day while it is typed, without rewriting the text', () => {
    fill();
    type('to', '12/12/2026');
    expect(refused()).toEqual([]);
    expect(el.querySelector<HTMLInputElement>('input[name="to"]')?.value).toBe('12/12/2026');
  });

  it('says what is missing only once Save is pressed, and goes to the first', async () => {
    document.body.append(fixture.nativeElement as HTMLElement); // focus needs it attached
    expect(el.querySelector('.invalid')).toBeNull();
    expect(refused()).toEqual(['Pick at least one instrument', 'Pick a day', 'Pick a day']);
    await fixture.whenStable();
    expect(document.activeElement?.tagName).toBe('MAT-SELECT');
    fill();
    expect(el.querySelector('.invalid')).toBeNull();
  });

  it('cannot save without a valid day', () => {
    fill();
    type('to', 'soon');
    expect(refused()).not.toEqual([]);
  });

  it('cannot save with an empty or fractional number', () => {
    fill();
    expect(refused()).toEqual([]);
    type('Fast', '');
    expect(refused()).not.toEqual([]);
    type('Fast', '9.5');
    expect(refused()).not.toEqual([]);
  });

  it('starts with an amount and cannot save without one', () => {
    fill();
    expect(el.querySelector<HTMLInputElement>('input[name="amount"]')?.value).toBe('100000');
    for (const bad of ['', '0', '-5']) {
      type('amount', bad);
      expect(refused()).not.toEqual([]);
    }
    type('amount', '5000');
    expect(refused()).toEqual([]);
  });

  it('starts with some slippage and takes 0 but not an empty one', () => {
    fill();
    expect(el.querySelector<HTMLInputElement>('input[name="slippage"]')?.value).toBe('0.05');
    for (const bad of ['', '-1']) {
      type('slippage', bad);
      expect(refused()).not.toEqual([]);
    }
    type('slippage', '0');
    expect(refused()).toEqual([]);
  });

  it('offers no index and marks an instrument the broker no longer lists', () => {
    const selects = fixture.debugElement.queryAll(By.directive(MatSelect));
    const options = (selects.at(-1)!.componentInstance as MatSelect).options;
    (selects.at(-1)!.componentInstance as MatSelect).open();
    fixture.detectChanges();
    const texts = options.map((o) => o.viewValue.replace(/\s+/g, ' ').trim());
    expect(texts.length).toBe(2);
    expect(texts[0]).toContain('not listed');
    expect(texts[1]).not.toContain('not listed');
  });

  it('does not write to a number input while the user types', () => {
    const input = el.querySelector<HTMLInputElement>('input[name="Fast"]')!;
    const write = vi.spyOn(input, 'value', 'set');
    Object.defineProperty(input, 'valueAsNumber', { value: NaN }); // "-", not a number yet
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    expect(write).not.toHaveBeenCalled();
    expect(refused()).not.toEqual([]);
  });

  it('shows no params for a strategy without fields', () => {
    pick(0, 'plain');
    expect(el.querySelector('input[name="Fast"]')).toBeNull();
    fill();
    expect(refused()).toEqual([]);
  });

  it('shows the API error and keeps the form', () => {
    fill();
    submit().click();
    http
      .expectOne('/api/v1/backtests')
      .flush(
        { error: 'macross: slow length must be longer than fast' },
        { status: 400, statusText: 'Bad Request' },
      );
    fixture.detectChanges();
    expect(el.querySelector('p.error')?.textContent).toContain('slow length');
    expect(submit().disabled).toBe(false);
  });
});

describe('BacktestForm starting from a saved backtest', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'new', component: BacktestForm },
          { path: ':id/edit', component: BacktestForm },
        ]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('starts with the saved settings, without an index or instruments that left the universe', async () => {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/new?from=3', BacktestForm);
    const el = harness.routeNativeElement as HTMLElement;
    http.expectOne('/api/v1/strategies').flush({ strategies: STRATEGIES });
    http.expectOne('/api/v1/market/universe').flush({ instruments: UNIVERSE });
    harness.detectChanges();
    expect(el.querySelector('form')).toBeNull(); // waits for the saved one

    http.expectOne('/api/v1/backtests/3').flush({
      id: 3,
      strategy: 'macross',
      params: { Fast: 12, Source: 0 },
      instrument_ids: [7, 8, 9],
      from_date: '2026-12-01',
      to_date: '2026-12-12',
      amount_per_trade_paise: 2_500_050,
      slippage_bps: 0,
      created_at: '2026-12-15T04:30:00Z',
    });
    harness.detectChanges();
    expect(el.textContent).toContain('2 instrument(s) left out');

    vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    el.querySelector<HTMLButtonElement>('button[type="submit"]')!.click();
    const req = http.expectOne('/api/v1/backtests');
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({
      strategy: 'macross',
      params: { Fast: 12, Source: 0 },
      instrument_ids: [7],
      from_date: '2026-12-01',
      to_date: '2026-12-12',
      amount_per_trade_paise: 2_500_050,
      slippage_bps: 0,
    });
    req.flush({ id: 4 }, { status: 201, statusText: 'Created' });
    vi.restoreAllMocks();
  });

  it('saves over the backtest it edits', async () => {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/3/edit', BacktestForm);
    const el = harness.routeNativeElement as HTMLElement;
    http.expectOne('/api/v1/strategies').flush({ strategies: STRATEGIES });
    http.expectOne('/api/v1/market/universe').flush({ instruments: UNIVERSE });
    const settings = {
      strategy: 'macross',
      params: { Fast: 12, Source: 0 },
      instrument_ids: [7],
      from_date: '2026-12-01',
      to_date: '2026-12-12',
      amount_per_trade_paise: 2_500_050,
      slippage_bps: 0,
    };
    http
      .expectOne('/api/v1/backtests/3')
      .flush({ ...settings, id: 3, created_at: '2026-12-15T04:30:00Z' });
    harness.detectChanges();
    expect(el.querySelector('h1')?.textContent).toBe('Edit backtest 3');
    expect(el.querySelector('.actions a')?.getAttribute('href')).toBe('/research/backtests/3');

    const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    el.querySelector<HTMLButtonElement>('button[type="submit"]')!.click();
    const req = http.expectOne({ method: 'PUT', url: '/api/v1/backtests/3' });
    expect(req.request.body).toEqual(settings);
    req.flush({ ...settings, id: 3 });
    expect(navigate).toHaveBeenCalledWith('/research/backtests/3', { info: RUN_ON_OPEN });
    vi.restoreAllMocks();
  });
});
