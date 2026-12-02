import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { Quote, Quotes } from './quotes';

describe('Quotes', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'market/quotes', component: Quotes }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  async function open(quotes: Quote[]): Promise<HTMLElement> {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/market/quotes', Quotes);
    await new Promise((r) => setTimeout(r)); // lets the first poll request go out
    http.expectOne('/api/v1/market/quotes').flush({ quotes });
    harness.detectChanges();
    return harness.routeNativeElement as HTMLElement;
  }

  it('shows each quote with its symbol and price in rupees', async () => {
    const el = await open([
      {
        instrument_id: 7,
        tradingsymbol: 'RELIANCE',
        segment: 'NSE_EQ',
        ltp_paise: 294810,
        volume: 4210000,
        oi: 0,
        at: new Date().toISOString(),
      },
    ]);
    const cells = [...el.querySelectorAll('tbody td')].map((td) => td.textContent?.trim());
    expect(cells.slice(0, 5)).toEqual(['RELIANCE', 'NSE_EQ', '2,948.10', '42,10,000', '—']);
  });

  it('falls back to the instrument id when the symbol is unknown', async () => {
    const el = await open([
      {
        instrument_id: 9,
        tradingsymbol: '',
        segment: '',
        ltp_paise: 100,
        volume: 0,
        oi: 0,
        at: new Date().toISOString(),
      },
    ]);
    expect(el.querySelector('tbody td')?.textContent?.trim()).toBe('#9');
  });

  it('sorts by price when the LTP header is clicked', async () => {
    const at = new Date().toISOString();
    const q = (id: number, sym: string, ltp: number): Quote => ({
      instrument_id: id,
      tradingsymbol: sym,
      segment: 'NSE_EQ',
      ltp_paise: ltp,
      volume: 0,
      oi: 0,
      at,
    });
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/market/quotes', Quotes);
    await new Promise((r) => setTimeout(r));
    http.expectOne('/api/v1/market/quotes').flush({
      quotes: [q(1, 'MID', 50000), q(2, 'HIGH', 900000), q(3, 'LOW', 100)],
    });
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    const symbols = () =>
      [...el.querySelectorAll('tbody tr td:first-child')].map((td) => td.textContent?.trim());

    const ltpHeader = [...el.querySelectorAll('th')].find((th) => th.textContent?.includes('LTP'));
    (ltpHeader?.querySelector('.mat-sort-header-container') as HTMLElement).click();
    harness.detectChanges();
    expect(symbols()).toEqual(['LOW', 'MID', 'HIGH']);
  });

  it('shows Loading… until the first poll answers', async () => {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/market/quotes', Quotes);
    await new Promise((r) => setTimeout(r));
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.textContent).toContain('Loading…');
    http.expectOne('/api/v1/market/quotes').flush({ quotes: [] });
    harness.detectChanges();
    expect(el.textContent).not.toContain('Loading…');
  });

  it('says when there are no ticks yet', async () => {
    const el = await open([]);
    expect(el.textContent).toContain('No ticks yet');
  });
});
