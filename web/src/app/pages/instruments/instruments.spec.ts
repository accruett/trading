import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { Instruments } from './instruments';
import { UniverseInstrument } from './instruments.service';

const RELIANCE: UniverseInstrument = {
  instrument_id: 7,
  segment: 'NSE_EQ',
  tradingsymbol: 'RELIANCE',
  name: 'RELIANCE INDUSTRIES',
  instrument_type: 'EQ',
  added_at: '2026-12-01T04:30:00Z',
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
    expect(cells[4]).toContain('10:00');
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
    http.expectOne({ method: 'DELETE', url: '/api/v1/market/universe/7' }).flush(null, {
      status: 204,
      statusText: 'No Content',
    });
    http.expectOne('/api/v1/market/universe').flush({ instruments: [] });
    harness.detectChanges();
    expect(el.querySelector('tbody')?.textContent).toContain('No instruments yet');
  });

  it('shows the API error when remove fails', async () => {
    const el = await open([RELIANCE]);
    (el.querySelector('tbody button.danger') as HTMLButtonElement).click();
    http
      .expectOne({ method: 'DELETE', url: '/api/v1/market/universe/7' })
      .flush({ error: 'instrument not in the universe' }, { status: 404, statusText: 'Not Found' });
    harness.detectChanges();
    expect(el.querySelector('p.error')?.textContent).toContain('instrument not in the universe');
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
    req.flush({ instruments: [] });
  });
});
