import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { StrategyRun, StrategyRunTrade } from '../strategy-runs.service';
import { StrategyRunDetail } from './strategy-run-detail';

const RUN: StrategyRun = {
  id: 3,
  strategy: 'macross',
  mode: 'paper',
  params: { Fast: 9 },
  instrument_ids: [7, 8],
  amount_per_trade_paise: 10_000_000,
  slippage_bps: 5,
  max_trades_per_day: 10,
  max_total_amount_paise: 50_000_000,
  created_at: '2026-12-15T04:30:00Z',
  stopped_at: null,
  status: 'running',
  last_heartbeat_at: '2026-12-15T04:31:00Z',
};
const CLOSED: StrategyRunTrade = {
  id: 1,
  segment: 'NSE_EQ',
  tradingsymbol: 'RELIANCE',
  side: 'long',
  quantity: 40,
  signal_at: '2026-12-15T04:35:01Z',
  entered_at: '2026-12-15T04:35:01Z',
  entry_price_paise: 245000,
  entry_reason: 'SMA cross',
  stop_paise: 240100,
  exited_at: '2026-12-15T07:50:02Z',
  exit_price_paise: 247450,
  exit_reason: 'stop loss',
  charges_paise: 8_000,
  pnl_paise: 90_000,
  pnl_percent: 0.918,
};
const TOTALS = { closed_trades: 1, open_trades: 1, pnl_paise: 90_000, charges_paise: 8_000 };
const OPEN: StrategyRunTrade = {
  ...CLOSED,
  id: 2,
  side: 'short',
  stop_paise: 0,
  exited_at: null,
  exit_price_paise: null,
  exit_reason: null,
  charges_paise: null,
  pnl_paise: null,
  pnl_percent: null,
};

describe('StrategyRunDetail', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;
  let el: HTMLElement;

  beforeEach(async () => {
    vi.useFakeTimers();
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'trading/runs/:id', component: StrategyRunDetail }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
    harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/trading/runs/3', StrategyRunDetail);
    el = harness.routeNativeElement as HTMLElement;
    http.expectOne('/api/v1/strategies').flush({
      strategies: [
        {
          name: 'macross',
          fields: [{ name: 'Fast', label: 'Fast SMA', type: 'number', default: 9 }],
        },
      ],
    });
    http
      .expectOne('/api/v1/market/universe')
      .flush({ instruments: [{ instrument_id: 7, tradingsymbol: 'RELIANCE' }] });
  });

  afterEach(() => {
    http.verify();
    vi.useRealTimers();
  });

  function answer(run: StrategyRun, trades: StrategyRunTrade[]): void {
    http.expectOne('/api/v1/strategy-runs/3').flush(run);
    http.expectOne('/api/v1/strategy-runs/3/trades').flush({ trades, totals: TOTALS });
    harness.detectChanges();
  }

  const rows = () =>
    [...el.querySelectorAll('tr.mat-mdc-row')].map((tr) =>
      [...tr.querySelectorAll('td')].map((d) => d.textContent?.trim()),
    );

  it('shows the settings, the status and the trades', () => {
    answer(RUN, [OPEN, CLOSED]);
    expect(el.querySelector('h1')?.textContent).toBe('Strategy run 3');
    expect(el.querySelector('.pill.ok')?.textContent).toBe('running');
    expect(el.querySelector('.stat')?.textContent).toContain('Fast SMA');
    expect([...el.querySelectorAll('dd')].map((d) => d.textContent)).toEqual([
      'paper',
      'RELIANCE, #8',
      '₹1,00,000.00',
      '0.05%',
      '10',
      '₹5,00,000.00',
      '15 Dec, 10:00 IST',
    ]);
    expect(rows()).toEqual([
      [
        'RELIANCE NSE_EQ',
        'short',
        '40',
        '15 Dec, 10:05:01.000',
        '15 Dec, 10:05:01.000',
        '2,450.00',
        '–',
        'open',
        '',
        '',
        '',
        'SMA cross',
      ],
      [
        'RELIANCE NSE_EQ',
        'long',
        '40',
        '15 Dec, 10:05:01.000',
        '15 Dec, 10:05:01.000',
        '2,450.00',
        '2,401.00',
        '15 Dec, 13:20:02.000',
        '2,474.50',
        '80.00',
        '+900.00 (+0.92%)',
        'SMA cross → stop loss',
      ],
    ]);
  });

  it('shows how the closed trades did', () => {
    answer(RUN, [OPEN, CLOSED]);
    const values = [...el.querySelectorAll('.results .value')];
    expect(values.map((v) => v.textContent)).toEqual(['₹900.00', '₹80.00', '1', '1']);
    expect(values[0].classList).toContain('up');
    const tones = [...el.querySelectorAll('td.mat-column-pnl')].map((d) =>
      d.classList.contains('up'),
    );
    expect(tones).toEqual([false, true]);
  });

  it('shows a trade that closes and a run that stops, without a reload', () => {
    answer(RUN, [OPEN]);
    vi.advanceTimersByTime(5_000);
    answer({ ...RUN, status: 'stopped', stopped_at: '2026-12-15T08:00:00Z' }, [
      { ...CLOSED, id: 2 },
    ]);
    expect(el.querySelector('.card-head')?.textContent).toContain('stopped 15 Dec, 13:30 IST');
    expect(rows()[0][11]).toBe('SMA cross → stop loss');
  });

  it('keeps what it shows when a refresh fails', () => {
    answer(RUN, [CLOSED]);
    vi.advanceTimersByTime(5_000);
    const failed = { status: 500, statusText: 'Server Error' };
    http.expectOne('/api/v1/strategy-runs/3').flush({ error: 'no run' }, failed);
    http.expectOne('/api/v1/strategy-runs/3/trades').flush({ error: 'no trades' }, failed);
    harness.detectChanges();
    expect([...el.querySelectorAll('p.error')].map((p) => p.textContent)).toEqual([
      'no run',
      'no trades',
    ]);
    expect(el.querySelector('dl')).not.toBeNull();
    expect(rows().length).toBe(1);
  });

  it('sorts by exit time, an open trade last', () => {
    answer(RUN, [OPEN, CLOSED]);
    el.querySelector<HTMLElement>('th.mat-column-exited')!.click();
    harness.detectChanges();
    expect(rows().map((r) => r[1])).toEqual(['long', 'short']);
  });

  it('says when there are no trades', () => {
    answer(RUN, []);
    expect(el.querySelector('tr.no-data')?.textContent).toContain('No trades yet');
  });

  it('shows the API error for a run that does not exist', () => {
    http
      .expectOne('/api/v1/strategy-runs/3')
      .flush({ error: 'strategy run not found' }, { status: 404, statusText: 'Not Found' });
    http.expectOne('/api/v1/strategy-runs/3/trades').flush({ trades: [], totals: TOTALS });
    harness.detectChanges();
    expect(el.querySelector('p.error')?.textContent).toBe('strategy run not found');
    expect(el.querySelector('dl')).toBeNull();
  });
});
