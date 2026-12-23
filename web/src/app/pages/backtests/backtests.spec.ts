import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';

import { answerConfirm, toast } from '../../testing/feedback';
import { Backtests } from './backtests';
import { Backtest } from './backtests.service';

const url = '/api/v1/backtests';
const MACROSS: Backtest = {
  id: 3,
  strategy: 'macross',
  params: { Timeframe: '5m', Fast: 9 },
  instrument_ids: [7, 8],
  from_date: '2026-12-01',
  to_date: '2026-12-12',
  amount_per_trade_paise: 10_000_000,
  slippage_bps: 5,
  created_at: '2026-12-15T04:30:00Z',
};

describe('Backtests', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Backtests>;
  let el: HTMLElement;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(Backtests);
    el = fixture.nativeElement as HTMLElement;
  });

  afterEach(() => http.verify());

  function open(list: Backtest[]): void {
    http.expectOne(url).flush({ backtests: list });
    http.expectOne('/api/v1/strategies').flush({
      strategies: [
        {
          name: 'macross',
          fields: [
            { name: 'Timeframe', label: 'Timeframe', type: 'select', default: '5m', options: [] },
            { name: 'Fast', label: 'Fast SMA', type: 'number', default: 9 },
          ],
        },
      ],
    });
    http
      .expectOne('/api/v1/market/universe')
      .flush({ instruments: [{ instrument_id: 7, tradingsymbol: 'RELIANCE' }] });
    fixture.detectChanges();
  }

  async function clickDelete(answer: 'Delete' | 'Cancel'): Promise<void> {
    el.querySelector<HTMLButtonElement>('tbody button.danger')?.click();
    await answerConfirm(answer);
  }

  it('lists a backtest, with the id of an instrument no longer in the universe', () => {
    open([MACROSS]);
    const cells = [...el.querySelectorAll('tbody td')].map((td) => td.textContent?.trim());
    expect(cells.slice(0, 4)).toEqual([
      '3',
      'macross',
      'Timeframe 5m · Fast SMA 9',
      'RELIANCE, #8',
    ]);
    expect(cells[4]).toMatch(/^01 Dec 2026 – 12 Dec 2026$/);
    expect(cells[5]).toContain('10:00');
    expect(el.querySelector('tbody a')?.textContent).toBe('3');
  });

  it('opens a backtest on a click on its row, but not on its Delete button', async () => {
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    open([MACROSS]);
    await clickDelete('Cancel');
    expect(navigate).not.toHaveBeenCalled();
    el.querySelector<HTMLElement>('td.mat-column-params')?.click();
    expect(navigate.mock.calls[0][0]).toEqual([3]);
    navigate.mockRestore();
  });

  it('sorts by the created time', () => {
    open([MACROSS, { ...MACROSS, id: 2, created_at: '2026-11-30T04:30:00Z' }]);
    const ids = () =>
      [...el.querySelectorAll('td.mat-column-id')].map((c) => c.textContent?.trim());
    expect(ids()).toEqual(['3', '2']);
    el.querySelector<HTMLElement>('th.mat-column-created')?.click();
    fixture.detectChanges();
    expect(ids()).toEqual(['2', '3']);
  });

  it('says when there are none', () => {
    open([]);
    expect(el.querySelector('tbody')?.textContent).toContain('No backtests yet');
  });

  it('deletes a backtest and takes it out of the list', async () => {
    open([MACROSS]);
    await clickDelete('Delete');
    http
      .expectOne({ method: 'DELETE', url: `${url}/3` })
      .flush(null, { status: 204, statusText: 'No Content' });
    fixture.detectChanges();
    expect(el.querySelector('tbody')?.textContent).toContain('No backtests yet');
  });

  it('keeps the backtest when the confirm is cancelled', async () => {
    open([MACROSS]);
    await clickDelete('Cancel');
    http.expectNone(`${url}/3`);
  });

  it('shows the API error when delete fails', async () => {
    open([MACROSS]);
    await clickDelete('Delete');
    http
      .expectOne({ method: 'DELETE', url: `${url}/3` })
      .flush({ error: 'backtest not found' }, { status: 404, statusText: 'Not Found' });
    fixture.detectChanges();
    expect(toast()).toContain('backtest not found');
  });
});
