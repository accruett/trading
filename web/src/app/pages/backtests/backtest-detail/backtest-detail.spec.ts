import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  TestRequest,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { toast } from '../../../testing/feedback';
import { RUN_ON_OPEN } from '../backtests.service';
import { BacktestDetail } from './backtest-detail';

const SAVED = {
  id: 3,
  strategy: 'macross',
  params: { Source: 3 },
  instrument_ids: [7, 8],
  from_date: '2026-12-01',
  to_date: '2026-12-12',
  amount_per_trade_paise: 10_000_000,
  slippage_bps: 5,
  created_at: '2026-12-15T04:30:00Z',
};

const TRADE = {
  id: 1,
  segment: 'NSE_EQ',
  tradingsymbol: 'RELIANCE',
  side: 'long',
  entered_at: '2026-12-01T04:35:00Z',
  entry_price_paise: 245000,
  entry_reason: 'SMA cross',
  exited_at: '2026-12-01T07:50:00Z',
  exit_price_paise: 247450,
  exit_reason: 'opposite SMA cross',
  quantity: 40,
  charges_paise: 8_000,
  pnl_paise: 90_000,
  pnl_percent: 0.918,
};
const LOSS = {
  ...TRADE,
  id: 2,
  exit_price_paise: 242550,
  pnl_paise: -106_000,
  pnl_percent: -1.082,
};
const SMALL = { ...TRADE, id: 4, quantity: 1, charges_paise: 200, pnl_paise: 2250 };
const OPEN = {
  ...TRADE,
  id: 3,
  exited_at: null,
  exit_price_paise: null,
  exit_reason: null,
  charges_paise: null,
  pnl_paise: null,
  pnl_percent: null,
};
const STATS = {
  closed_trades: 3,
  open_trades: 1,
  pnl_paise: -13_750,
  charges_paise: 16_200,
  win_rate_percent: 66.666,
  average_win_paise: 46_125,
  average_loss_paise: null,
  max_drawdown_paise: 106_000,
};

describe('BacktestDetail', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;
  /** The trades request made on opening the page, not answered yet. */
  let firstTrades: TestRequest;

  beforeEach(async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'research/backtests/:id', component: BacktestDetail }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
    harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/research/backtests/3', BacktestDetail);
    http.expectOne('/api/v1/strategies').flush({
      strategies: [
        {
          name: 'macross',
          fields: [
            {
              name: 'Source',
              label: 'Source',
              type: 'select',
              default: 3,
              options: [{ value: 3, label: 'Close' }],
            },
          ],
        },
      ],
    });
    http
      .expectOne('/api/v1/market/universe')
      .flush({ instruments: [{ instrument_id: 7, tradingsymbol: 'RELIANCE' }] });
    firstTrades = http.expectOne('/api/v1/backtests/3/trades');
  });

  afterEach(() => http.verify());

  it('shows the settings and links Duplicate and Edit to the filled form', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.querySelector('h1')?.textContent).toBe('Backtest 3');
    expect(el.querySelector('.stat')?.textContent).toContain('Close');
    const values = [...el.querySelectorAll('dd')].map((d) => d.textContent);
    expect(values.slice(0, 4)).toEqual([
      'RELIANCE, #8',
      '01 Dec 2026 – 12 Dec 2026',
      '₹1,00,000.00',
      '0.05%',
    ]);
    const links = [...el.querySelectorAll('a.button')].map((a) => a.getAttribute('href'));
    expect(links).toEqual(['/research/backtests/new?from=3', '/research/backtests/3/edit']);
  });

  it('sorts the trades by P&L, an open one lowest', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    firstTrades.flush({ trades: [TRADE, OPEN, LOSS], stats: STATS });
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    const header = el.querySelector<HTMLElement>('th.mat-column-pnl')!;
    const pnl = () =>
      [...el.querySelectorAll('td.mat-column-pnl')].map((c) => c.textContent?.trim().split(' ')[0]);
    header.click();
    harness.detectChanges();
    expect(pnl()).toEqual(['', '-1,060.00', '+900.00']);
    header.click();
    harness.detectChanges();
    expect(pnl()).toEqual(['+900.00', '-1,060.00', '']);
  });

  it('runs the backtest once and says when it has finished', () => {
    firstTrades.flush({ trades: [], stats: null });
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.querySelector('tr.no-data')?.textContent).toContain('has not run yet');
    const button = el.querySelector<HTMLButtonElement>('.actions button')!;
    button.click();
    harness.detectChanges();
    expect(button.disabled).toBe(true);
    expect(button.textContent?.trim()).toBe('Running…');
    http
      .expectOne({ method: 'POST', url: '/api/v1/backtests/3/run' })
      .flush(null, { status: 204, statusText: 'No Content' });
    http.expectOne('/api/v1/backtests/3').flush({ ...SAVED, to_date: '2026-12-11' });
    harness.detectChanges();
    expect(button.disabled).toBe(false);
    expect(toast()).toContain('finished');

    // Settings edited in another tab show up with their results.
    expect(el.querySelector('dl')?.textContent).toContain('11 Dec 2026');
    // The old trades are gone while the new ones load.
    expect(el.querySelector('tr.no-data app-loading')).not.toBeNull();
    http
      .expectOne('/api/v1/backtests/3/trades')
      .flush({ trades: [TRADE, LOSS, OPEN, SMALL], stats: STATS });
    harness.detectChanges();
    const rows = [...el.querySelectorAll('tr.mat-mdc-row')].map((tr) =>
      [...tr.querySelectorAll('td')].map((d) => d.textContent?.trim()),
    );
    expect(rows[0]).toEqual([
      'RELIANCE NSE_EQ',
      'long',
      '40',
      '01 Dec 2026, 10:05',
      '2,450.00',
      '01 Dec 2026, 13:20',
      '2,474.50',
      '80.00',
      '+900.00 (+0.92%)',
      'SMA cross → opposite SMA cross',
    ]);
    expect(rows[1][8]).toBe('-1,060.00 (-1.08%)');
    expect(rows[2].slice(5)).toEqual(['open', '', '', '', 'SMA cross']);
    const tones = [...el.querySelectorAll('td.mat-column-pnl')].map((d) =>
      ['up', 'down'].filter((c) => d.classList.contains(c)).join(),
    );
    expect(tones).toEqual(['up', 'down', '', 'up']);
    const results = el.querySelector('.results')!;
    expect(results.querySelectorAll('.card').length).toBe(8);
    expect(results.querySelector('h2')?.textContent).toBe('Results');
    expect([...results.querySelectorAll('.value')].map((v) => v.textContent)).toEqual([
      '₹-137.50',
      '₹162.00',
      '3',
      '1',
      '66.7%',
      '₹461.25',
      '–',
      '₹1,060.00',
    ]);
    expect(results.querySelector('.value')?.classList).toContain('down');
  });

  it('drops a slow first load of the trades once a run has finished', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    el.querySelector<HTMLButtonElement>('.actions button')!.click();
    http
      .expectOne('/api/v1/backtests/3/run')
      .flush(null, { status: 204, statusText: 'No Content' });
    http.expectOne('/api/v1/backtests/3').flush({ ...SAVED, to_date: '2026-12-11' });
    expect(firstTrades.cancelled).toBe(true);
    http.expectOne('/api/v1/backtests/3/trades').flush({ trades: [], stats: null });
  });

  it('shows why the trades did not load, next to the settings', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    el.querySelector<HTMLButtonElement>('.actions button')!.click();
    http
      .expectOne('/api/v1/backtests/3/run')
      .flush(null, { status: 204, statusText: 'No Content' });
    http.expectOne('/api/v1/backtests/3').flush({ ...SAVED, to_date: '2026-12-11' });
    http
      .expectOne('/api/v1/backtests/3/trades')
      .flush({ error: 'failed to list the trades' }, { status: 500, statusText: 'Server Error' });
    harness.detectChanges();
    expect(el.querySelector('p.error')?.textContent).toBe('failed to list the trades');
    expect(el.querySelector('dl')).not.toBeNull();
  });

  it('cancels the run when the user leaves the page', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    el.querySelector<HTMLButtonElement>('.actions button')!.click();
    const req = http.expectOne('/api/v1/backtests/3/run');
    harness.fixture.destroy();
    expect(req.cancelled).toBe(true);
  });

  it('shows why a run failed and lets the user try again', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    const button = el.querySelector<HTMLButtonElement>('.actions button')!;
    button.click();
    http
      .expectOne('/api/v1/backtests/3/run')
      .flush({ error: 'the backtest failed' }, { status: 500, statusText: 'Server Error' });
    harness.detectChanges();
    expect(toast()).toContain('the backtest failed');
    expect(el.querySelector('p.notice')).toBeNull();
    expect(button.disabled).toBe(false);
  });

  it('shows the API error for a backtest that does not exist', () => {
    http
      .expectOne('/api/v1/backtests/3')
      .flush({ error: 'backtest not found' }, { status: 404, statusText: 'Not Found' });
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.querySelector('p.error')?.textContent).toBe('backtest not found');
    expect(el.querySelector('a.button')).toBeNull();
  });
});

describe('BacktestDetail opened by Save & run', () => {
  it('starts the run at once', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'research/backtests/:id', component: BacktestDetail }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    const http = TestBed.inject(HttpTestingController);
    await RouterTestingHarness.create();
    await TestBed.inject(Router).navigateByUrl('/research/backtests/3', { info: RUN_ON_OPEN });
    http.expectOne({ method: 'POST', url: '/api/v1/backtests/3/run' });
  });
});
