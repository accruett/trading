import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  TestRequest,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { BacktestDetail } from './backtest-detail';

const SAVED = {
  id: 3,
  strategy: 'macross',
  params: { Source: 3 },
  instrument_ids: [7, 8],
  from_date: '2026-12-01',
  to_date: '2026-12-12',
  created_at: '2026-12-15T04:30:00Z',
};

const ENTRY = {
  id: 1,
  segment: 'NSE_EQ',
  tradingsymbol: 'RELIANCE',
  side: 'long',
  entered_at: '2026-12-01T04:35:00Z',
  price_paise: 245050,
  reason: 'SMA cross',
};

describe('BacktestDetail', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;
  /** The entries request made on opening the page, not answered yet. */
  let firstEntries: TestRequest;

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
    firstEntries = http.expectOne('/api/v1/backtests/3/entries');
  });

  afterEach(() => http.verify());

  it('shows the settings and links Duplicate to the filled form', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.querySelector('h1')?.textContent).toBe('Backtest 3');
    expect(el.querySelector('.stat')?.textContent).toContain('Close');
    const values = [...el.querySelectorAll('dd')].map((d) => d.textContent);
    expect(values.slice(0, 2)).toEqual(['RELIANCE, #8', '01 Dec 2026 – 12 Dec 2026']);
    expect(el.querySelector('a.button')?.getAttribute('href')).toBe(
      '/research/backtests/new?from=3',
    );
  });

  it('runs the backtest once and says when it has finished', () => {
    firstEntries.flush({ entries: [] });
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
    harness.detectChanges();
    expect(button.disabled).toBe(false);
    expect(el.querySelector('p.notice')?.textContent).toContain('finished');

    // The old entries are gone while the new ones load.
    expect(el.querySelector('tr.no-data app-loading')).not.toBeNull();
    http.expectOne('/api/v1/backtests/3/entries').flush({ entries: [ENTRY] });
    harness.detectChanges();
    const cells = [...el.querySelectorAll('tr.mat-mdc-row td')].map((d) => d.textContent?.trim());
    expect(cells).toEqual([
      '01 Dec 2026, 10:05',
      'RELIANCE NSE_EQ',
      'long',
      '2,450.50',
      'SMA cross',
    ]);
  });

  it('drops a slow first load of the entries once a run has finished', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    el.querySelector<HTMLButtonElement>('.actions button')!.click();
    http
      .expectOne('/api/v1/backtests/3/run')
      .flush(null, { status: 204, statusText: 'No Content' });
    expect(firstEntries.cancelled).toBe(true);
    http.expectOne('/api/v1/backtests/3/entries').flush({ entries: [] });
  });

  it('shows why the entries did not load, next to the settings', () => {
    http.expectOne('/api/v1/backtests/3').flush(SAVED);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    el.querySelector<HTMLButtonElement>('.actions button')!.click();
    http
      .expectOne('/api/v1/backtests/3/run')
      .flush(null, { status: 204, statusText: 'No Content' });
    http
      .expectOne('/api/v1/backtests/3/entries')
      .flush({ error: 'failed to list the entries' }, { status: 500, statusText: 'Server Error' });
    harness.detectChanges();
    expect(el.querySelector('p.error')?.textContent).toBe('failed to list the entries');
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
    expect(el.querySelector('p.error')?.textContent).toBe('the backtest failed');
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
