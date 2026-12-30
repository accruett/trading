import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { MatSelect } from '@angular/material/select';
import { By } from '@angular/platform-browser';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { StrategyRunForm } from './strategy-run-form';

const url = '/api/v1/strategy-runs';
const STRATEGIES = [
  { name: 'macross', fields: [{ name: 'Fast', label: 'Fast SMA', type: 'number', default: 9 }] },
];
/** 9 is an index, which cannot be bought; 6 is no longer listed, so it gets no live prices. */
const UNIVERSE = [
  { instrument_id: 6, tradingsymbol: 'OLDCO', instrument_type: 'EQ', listed: false },
  { instrument_id: 7, tradingsymbol: 'RELIANCE', instrument_type: 'EQ', listed: true },
  { instrument_id: 9, tradingsymbol: 'NIFTY 50', instrument_type: 'INDEX', listed: true },
];

describe('StrategyRunForm', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;
  let el: HTMLElement;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'new', component: StrategyRunForm }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    http.verify();
  });

  /** Opens the form; saved is the run that ?from= loads. */
  async function open(path: string, saved?: object): Promise<void> {
    harness = await RouterTestingHarness.create(path);
    if (saved) {
      http.expectOne(`${url}/3`).flush(saved);
    }
    http.expectOne('/api/v1/strategies').flush({ strategies: STRATEGIES });
    http.expectOne('/api/v1/market/universe').flush({ instruments: UNIVERSE });
    harness.detectChanges();
    el = harness.routeNativeElement!;
  }

  function type(name: string, value: string): void {
    const input = el.querySelector<HTMLInputElement>(`input[name="${name}"]`)!;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    harness.detectChanges();
  }

  function pickInstruments(ids: number[]): void {
    const selects = harness.fixture.debugElement.queryAll(By.directive(MatSelect));
    (selects.at(-1)!.componentInstance as MatSelect).valueChange.emit(ids);
    harness.detectChanges();
  }

  function submit(): void {
    el.querySelector<HTMLButtonElement>('button[type="submit"]')!.click();
    harness.detectChanges();
  }

  it('creates a paper run and goes back to the list', async () => {
    await open('/new');
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    pickInstruments([7]);
    type('Fast', '12');
    type('amount', '1.15');
    type('slippage', '0.07');
    type('maxTrades', '4');
    type('maxTotal', '2.3');
    submit();
    const req = http.expectOne(url);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({
      strategy: 'macross',
      mode: 'paper',
      params: { Fast: 12 },
      instrument_ids: [7],
      amount_per_trade_paise: 115,
      slippage_bps: 7,
      max_trades_per_day: 4,
      max_total_amount_paise: 230,
    });
    req.flush({ id: 1 }, { status: 201, statusText: 'Created' });
    expect(navigate).toHaveBeenCalledWith('/trading/runs');
  });

  it('says what is missing and sends nothing', async () => {
    await open('/new');
    type('Fast', '');
    type('amount', '');
    submit();
    const problems = [...el.querySelectorAll('.invalid mat-hint')].map((h) => h.textContent);
    expect(problems).toEqual([
      'Enter a whole number',
      'Pick at least one instrument',
      'Enter an amount above 0',
    ]);
    http.expectNone(url);
  });

  it('wants a whole number of trades and a total of at least one trade', async () => {
    await open('/new');
    pickInstruments([7]);
    type('maxTrades', '1.5');
    type('maxTotal', '99999');
    submit();
    const problems = [...el.querySelectorAll('.invalid mat-hint')].map((h) => h.textContent);
    expect(problems).toEqual([
      'Enter a whole number above 0',
      'Enter at least the amount per trade',
    ]);
    http.expectNone(url);
  });

  it('starts with the settings of the run to duplicate, without an index or unlisted stock', async () => {
    await open('/new?from=3', {
      id: 3,
      strategy: 'macross',
      mode: 'paper',
      params: { Fast: 5 },
      instrument_ids: [6, 7, 9],
      amount_per_trade_paise: 5_000_000,
      slippage_bps: 0,
      max_trades_per_day: 3,
      max_total_amount_paise: 6_000_000,
    });
    expect(el.textContent).toContain('2 instrument(s) left out');
    submit();
    const req = http.expectOne(url);
    expect(req.request.body).toEqual({
      strategy: 'macross',
      mode: 'paper',
      params: { Fast: 5 },
      instrument_ids: [7],
      amount_per_trade_paise: 5_000_000,
      slippage_bps: 0,
      max_trades_per_day: 3,
      max_total_amount_paise: 6_000_000,
    });
    req.flush({ error: 'slow length' }, { status: 400, statusText: 'Bad Request' });
    harness.detectChanges();
    expect(el.querySelector('.error')?.textContent).toContain('slow length');
  });
});
