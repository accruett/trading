import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { UniverseInstrument } from '../instruments/instruments.service';
import { Candles, toRows } from './candles';
import { Candle } from './candles.service';

describe('Candles', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'market/candles', component: Candles }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const tick = () => new Promise((r) => setTimeout(r));

  const instrument = (id: number, symbol: string): UniverseInstrument => ({
    instrument_id: id,
    segment: 'NSE_EQ',
    tradingsymbol: symbol,
    name: symbol,
    instrument_type: 'EQ',
    added_at: '2026-11-20T04:00:00Z',
    listed: true,
  });

  const candle = (startAt: string, close: number, forming = false): Candle => ({
    start_at: startAt,
    open_paise: 100_00,
    high_paise: 102_00,
    low_paise: 99_50,
    close_paise: close,
    volume: 1284330,
    forming,
  });

  /** The pending candles request: its query parameters, answered with candles. */
  function answer(candles: Candle[]): Record<string, string> {
    const req = http.expectOne((r) => r.url === '/api/v1/market/candles');
    const params = Object.fromEntries(
      req.request.params.keys().map((k) => [k, req.request.params.get(k) ?? '']),
    );
    req.flush({ candles });
    return params;
  }

  async function open(universe: UniverseInstrument[]): Promise<RouterTestingHarness> {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/market/candles', Candles);
    harness.detectChanges();
    http.expectOne('/api/v1/market/universe').flush({ instruments: universe });
    harness.detectChanges();
    await tick();
    return harness;
  }

  it("asks for the first instrument's 1m candles and shows them in IST", async () => {
    const harness = await open([instrument(7, 'RELIANCE'), instrument(9, 'TCS')]);
    expect(
      answer([
        candle('2026-11-25T03:46:00Z', 101_00, true),
        candle('2026-11-25T03:45:00Z', 100_00),
      ]),
    ).toEqual({ instrument_id: '7', timeframe: '1m', limit: '500' });
    harness.detectChanges();

    const el = harness.routeNativeElement as HTMLElement;
    const first = [...el.querySelectorAll('tbody tr:first-child td')].map((td) =>
      td.textContent?.trim(),
    );
    expect(first).toEqual([
      '25 Nov 2026, 09:16 forming',
      '100.00',
      '102.00',
      '99.50',
      '101.00',
      '+1.00%',
      '12,84,330',
    ]);
  });

  it('clears the rows while a new query loads', async () => {
    const harness = await open([instrument(7, 'RELIANCE')]);
    answer([candle('2026-11-25T03:45:00Z', 100_00)]);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.querySelectorAll('tbody tr:not(.no-data)').length).toBe(1);

    (
      harness.routeDebugElement?.componentInstance as { timeframe: { set(v: string): void } }
    ).timeframe.set('1d');
    harness.detectChanges();
    await tick();
    harness.detectChanges();
    expect(el.querySelectorAll('tbody tr:not(.no-data)').length).toBe(0);
    expect(answer([candle('2026-11-24T18:30:00Z', 100_00)])['timeframe']).toBe('1d');
    harness.detectChanges();
    expect(el.querySelector('tbody td')?.textContent?.trim()).toBe('25 Nov 2026');
  });

  it('says when the universe is empty, without asking for candles', async () => {
    const harness = await open([]);
    harness.detectChanges();
    expect((harness.routeNativeElement as HTMLElement).textContent).toContain(
      'The universe is empty',
    );
  });

  it('says when nothing is stored', async () => {
    const harness = await open([instrument(7, 'RELIANCE')]);
    answer([]);
    harness.detectChanges();
    expect((harness.routeNativeElement as HTMLElement).textContent).toContain(
      'No candles stored for this instrument and timeframe.',
    );
  });

  it('shows the API error', async () => {
    const harness = await open([instrument(7, 'RELIANCE')]);
    http
      .expectOne((r) => r.url === '/api/v1/market/candles')
      .flush({ error: 'failed to load candles' }, { status: 500, statusText: 'Server Error' });
    harness.detectChanges();
    expect((harness.routeNativeElement as HTMLElement).textContent).toContain(
      'failed to load candles',
    );
  });

  it('compares each close with the older candle and shows day candles without a time', () => {
    const rows = toRows(
      [
        candle('2026-11-25T18:30:00Z', 99_00),
        candle('2026-11-24T18:30:00Z', 99_00),
        candle('2026-11-23T18:30:00Z', 100_00),
      ],
      true,
    );
    expect(rows.map((r) => [r.time, r.change, r.tone])).toEqual([
      ['26 Nov 2026', '0.00%', ''],
      ['25 Nov 2026', '-1.00%', 'down'],
      ['24 Nov 2026', '', ''],
    ]);
  });
});
