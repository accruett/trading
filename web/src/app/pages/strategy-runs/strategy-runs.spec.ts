import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';

import { answerConfirm, toast } from '../../testing/feedback';
import { StrategyRuns } from './strategy-runs';
import { StrategyRun } from './strategy-runs.service';

const url = '/api/v1/strategy-runs';
const ACTIVE: StrategyRun = {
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
const STOPPED: StrategyRun = {
  ...ACTIVE,
  id: 2,
  stopped_at: '2026-12-16T04:30:00Z',
  status: 'stopped',
};

describe('StrategyRuns', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<StrategyRuns>;
  let el: HTMLElement;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(StrategyRuns);
    el = fixture.nativeElement as HTMLElement;
  });

  afterEach(() => http.verify());

  function answerList(list: StrategyRun[]): void {
    TestBed.tick(); // sends the request a changed refresh asks for
    http.expectOne(url).flush({ strategy_runs: list });
    fixture.detectChanges();
  }

  function open(list: StrategyRun[]): void {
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
    answerList(list);
  }

  const stopButtons = () => el.querySelectorAll<HTMLButtonElement>('tbody button.danger');

  it('lists the runs, with Stop only on an active one', () => {
    open([ACTIVE, STOPPED]);
    const cells = [...el.querySelectorAll('tbody tr:first-child td')].map((td) =>
      td.textContent?.trim(),
    );
    expect(cells.slice(0, 6)).toEqual([
      '3',
      'macross',
      'paper',
      'Fast SMA 9',
      'RELIANCE, #8',
      'running',
    ]);
    const statuses = [...el.querySelectorAll('td.mat-column-status')].map((c) => c.textContent);
    expect(statuses[1]).toContain('stopped');
    expect(statuses[1]).toContain('10:00');
    expect(stopButtons().length).toBe(1);
  });

  it('shows a run the engine has not started, and one that went silent', () => {
    open([
      { ...ACTIVE, status: 'starting', last_heartbeat_at: null },
      { ...ACTIVE, id: 2, status: 'not_responding' },
    ]);
    const statuses = [...el.querySelectorAll('td.mat-column-status')].map((c) =>
      c.textContent?.trim(),
    );
    expect(statuses).toEqual(['starting', 'not responding']);
    expect(stopButtons().length).toBe(2);
  });

  it('links a run to its page, and Duplicate to the form with the run', () => {
    open([STOPPED]);
    expect(el.querySelector('td.mat-column-id a')?.getAttribute('href')).toBe('/trading/runs/2');
    expect(el.querySelector('td.mat-column-actions a')?.getAttribute('href')).toBe('/new?from=2');
  });

  it('says when there are none', () => {
    open([]);
    expect(el.querySelector('tbody')?.textContent).toContain('No strategy runs yet');
  });

  it('stops a run and loads the list again', async () => {
    open([ACTIVE]);
    stopButtons()[0].click();
    await answerConfirm('Stop');
    http
      .expectOne({ method: 'POST', url: `${url}/3/stop` })
      .flush(null, { status: 204, statusText: 'No Content' });
    answerList([{ ...STOPPED, id: 3 }]);
    expect(stopButtons().length).toBe(0);
  });

  it('keeps the rows when a refresh fails, and their buttons when it works again', async () => {
    open([ACTIVE]);
    const button = stopButtons()[0];
    button.click();
    await answerConfirm('Stop');
    http
      .expectOne(`${url}/3/stop`)
      .flush({ error: 'failed to stop' }, { status: 500, statusText: 'Server Error' });
    TestBed.tick();
    http
      .expectOne(url)
      .flush({ error: 'failed to list' }, { status: 500, statusText: 'Server Error' });
    fixture.detectChanges();
    expect(el.querySelector('p.error')?.textContent).toContain('failed to list');
    expect(stopButtons()[0]).toBe(button);

    button.click();
    await answerConfirm('Stop');
    http
      .expectOne(`${url}/3/stop`)
      .flush({ error: 'failed to stop' }, { status: 500, statusText: 'Server Error' });
    answerList([{ ...ACTIVE, last_heartbeat_at: '2026-12-15T04:32:00Z' }]);
    expect(el.querySelector('p.error')).toBeNull();
    expect(stopButtons()[0]).toBe(button);
  });

  it('keeps the run when the confirm is cancelled', async () => {
    open([ACTIVE]);
    stopButtons()[0].click();
    await answerConfirm('Cancel');
    http.expectNone(`${url}/3/stop`);
  });

  it('shows the API error when stop fails', async () => {
    open([ACTIVE]);
    stopButtons()[0].click();
    await answerConfirm('Stop');
    http
      .expectOne(`${url}/3/stop`)
      .flush(
        { error: 'no active strategy run with this id' },
        { status: 404, statusText: 'Not Found' },
      );
    answerList([STOPPED]);
    expect(toast()).toContain('no active strategy run');
  });
});
