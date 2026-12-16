import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { BacktestDetail } from './backtest-detail';

describe('BacktestDetail', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;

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
  });

  afterEach(() => http.verify());

  it('shows the settings and links Duplicate to the filled form', () => {
    http.expectOne('/api/v1/backtests/3').flush({
      id: 3,
      strategy: 'macross',
      params: { Source: 3 },
      instrument_ids: [7, 8],
      from_date: '2026-12-01',
      to_date: '2026-12-12',
      created_at: '2026-12-15T04:30:00Z',
    });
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
