import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { answerConfirm, toast } from '../../testing/feedback';
import { Instruments } from './instruments';
import { UniverseInstrument } from './instruments.service';

const RELIANCE: UniverseInstrument = {
  instrument_id: 7,
  segment: 'NSE_EQ',
  tradingsymbol: 'RELIANCE',
  name: 'RELIANCE INDUSTRIES',
  instrument_type: 'EQ',
  added_at: '2026-12-01T04:30:00Z',
  history_from: null,
  first_candle_at: '2022-12-05T09:15:00+05:30',
  listed: true,
};

describe('Instruments', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'market/instruments', component: Instruments }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function open(list: UniverseInstrument[]): Promise<HTMLElement> {
    harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/market/instruments', Instruments);
    http.expectOne('/api/v1/market/universe').flush({ instruments: list });
    harness.detectChanges();
    return harness.routeNativeElement as HTMLElement;
  }

  it('lists the universe with the added time in IST', async () => {
    const el = await open([RELIANCE]);
    const cells = [...el.querySelectorAll('tbody td')].map((td) => td.textContent?.trim());
    expect(cells.slice(0, 4)).toEqual(['RELIANCE', 'RELIANCE INDUSTRIES', 'NSE_EQ', 'EQ']);
    expect(cells[5]).toBe('05 Dec 2022');
    expect(cells[6]).toContain('10:00');
  });

  it('shows a dash for an instrument without candles', async () => {
    const el = await open([{ ...RELIANCE, first_candle_at: null }]);
    expect(el.querySelector('td.mat-column-firstCandle')?.textContent?.trim()).toBe('–');
  });

  it('marks an instrument the broker no longer lists', async () => {
    const el = await open([{ ...RELIANCE, listed: false }]);
    expect(el.querySelector('tbody .pill.warn')?.textContent?.trim()).toBe('not listed');
  });

  it('says when the universe is empty', async () => {
    const el = await open([]);
    expect(el.querySelector('tbody')?.textContent).toContain('No instruments yet');
  });

  it('remove deletes the instrument and reloads the list', async () => {
    const el = await open([RELIANCE]);
    (el.querySelector('tbody button.danger') as HTMLButtonElement).click();
    await answerConfirm('Remove');
    http.expectOne({ method: 'DELETE', url: '/api/v1/market/universe/7' }).flush(null, {
      status: 204,
      statusText: 'No Content',
    });
    http.expectOne('/api/v1/market/universe').flush({ instruments: [] });
    harness.detectChanges();
    expect(el.querySelector('tbody')?.textContent).toContain('No instruments yet');
  });

  it('keeps the instrument when the confirm is cancelled', async () => {
    const el = await open([RELIANCE]);
    (el.querySelector('tbody button.danger') as HTMLButtonElement).click();
    await answerConfirm('Cancel');
    http.expectNone('/api/v1/market/universe/7');
  });

  it('shows the API error when remove fails', async () => {
    const el = await open([RELIANCE]);
    (el.querySelector('tbody button.danger') as HTMLButtonElement).click();
    await answerConfirm('Remove');
    http
      .expectOne({ method: 'DELETE', url: '/api/v1/market/universe/7' })
      .flush({ error: 'instrument not in the universe' }, { status: 404, statusText: 'Not Found' });
    harness.detectChanges();
    expect(toast()).toContain('instrument not in the universe');
  });

  describe('picking the day the candles start', () => {
    const RUN = '/api/v1/system/jobs/marketd/candle-history/run';

    /** Types a day and answers the save; the sync's start is not answered yet. */
    async function pick(): Promise<HTMLElement> {
      const el = await open([RELIANCE]);
      const input = el.querySelector<HTMLInputElement>('input[name="history"]')!;
      input.value = '1/1/2021';
      input.dispatchEvent(new Event('input'));
      input.dispatchEvent(new Event('change'));
      const req = http.expectOne('/api/v1/market/universe/7/history');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual({ from: '2021-01-01' });
      http.expectNone(RUN);
      req.flush(null, { status: 204, statusText: 'No Content' });
      return el;
    }

    it('saves it, starts the sync and shows the saved day', async () => {
      const el = await pick();
      http.expectOne({ method: 'POST', url: RUN }).flush({}, { status: 202, statusText: 'OK' });
      http
        .expectOne('/api/v1/market/universe')
        .flush({ instruments: [{ ...RELIANCE, history_from: '2021-01-01' }] });
      harness.detectChanges();
      expect(toast()).toContain('has started');
      expect(el.querySelector<HTMLInputElement>('input[name="history"]')?.value).toBe('1 Jan 2021');
    });

    it('says when a sync is already running', async () => {
      await pick();
      http
        .expectOne(RUN)
        .flush({ error: 'job is already running' }, { status: 409, statusText: 'Conflict' });
      http.expectOne('/api/v1/market/universe').flush({ instruments: [RELIANCE] });
      harness.detectChanges();
      expect(toast()).toContain('already running');
    });

    it('shows when marketd is down', async () => {
      await pick();
      http
        .expectOne(RUN)
        .flush({ error: 'marketd is not reachable' }, { status: 502, statusText: 'Bad Gateway' });
      harness.detectChanges();
      expect(toast()).toContain('marketd is not reachable');
    });
  });

  it('searches after typing 2+ characters', async () => {
    const el = await open([]);
    const input = el.querySelector('input[name="q"]') as HTMLInputElement;
    input.value = 'r';
    input.dispatchEvent(new Event('input'));
    await new Promise((r) => setTimeout(r, 300));
    http.expectNone((r) => r.url === '/api/v1/market/instruments/search');

    input.value = 'rel';
    input.dispatchEvent(new Event('input'));
    await new Promise((r) => setTimeout(r, 300));
    const req = http.expectOne((r) => r.url === '/api/v1/market/instruments/search');
    expect(req.request.params.get('q')).toBe('rel');
    input.focus();
    req.flush({ instruments: [] });
    await harness.fixture.whenStable();
    const options = () => document.querySelector('.cdk-overlay-container')?.textContent;
    expect(options()).toContain('matches “rel”');

    input.value = 'reli'; // not answered yet
    input.dispatchEvent(new Event('input'));
    harness.detectChanges();
    expect(options()).not.toContain('matches “');
  });
});
