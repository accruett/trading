import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { InstrumentMatch, InstrumentsService, UniverseInstrument } from './instruments.service';

describe('InstrumentsService', () => {
  let svc: InstrumentsService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    svc = TestBed.inject(InstrumentsService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('universe gets the list', () => {
    const list: UniverseInstrument[] = [
      {
        instrument_id: 7,
        segment: 'NSE_EQ',
        tradingsymbol: 'RELIANCE',
        name: 'RELIANCE INDUSTRIES',
        instrument_type: 'EQ',
        added_at: '2026-12-01T04:30:00Z',
        history_from: null,
        first_candle_at: null,
        listed: true,
      },
    ];
    let got: UniverseInstrument[] | undefined;
    svc.universe().subscribe((l) => (got = l));
    const req = http.expectOne('/api/v1/market/universe');
    expect(req.request.method).toBe('GET');
    req.flush({ instruments: list });
    expect(got).toEqual(list);
  });

  it('search sends q as a query parameter', () => {
    let got: InstrumentMatch[] | undefined;
    svc.search('M&M').subscribe((l) => (got = l));
    const req = http.expectOne((r) => r.url === '/api/v1/market/instruments/search');
    expect(req.request.params.get('q')).toBe('M&M');
    req.flush({ instruments: [] });
    expect(got).toEqual([]);
  });

  it('add puts and remove deletes the id', () => {
    svc.add(7).subscribe();
    const put = http.expectOne('/api/v1/market/universe/7');
    expect(put.request.method).toBe('PUT');
    put.flush(null, { status: 204, statusText: 'No Content' });

    svc.remove(7).subscribe();
    const del = http.expectOne('/api/v1/market/universe/7');
    expect(del.request.method).toBe('DELETE');
    del.flush(null, { status: 204, statusText: 'No Content' });
  });
});
