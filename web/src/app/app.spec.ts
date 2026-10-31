import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { App } from './app';

describe('App', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [App],
      // real HttpClient, but requests go to a fake backend we control
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify()); // fail if a request was made that the test didn't expect

  it('shows the system status from the API', async () => {
    const fixture = TestBed.createComponent(App);
    http.expectOne('/api/v1/system/status').flush({ version: 'v1.2.3', services: [] });
    await fixture.whenStable();

    const page = fixture.nativeElement as HTMLElement;
    expect(page.querySelector('h1')?.textContent).toContain('Accruett Trading');
    expect(page.querySelector('pre')?.textContent).toContain('v1.2.3');
  });

  it('shows an error when the API is down', async () => {
    const fixture = TestBed.createComponent(App);
    http.expectOne('/api/v1/system/status').flush('down', { status: 503, statusText: 'Unavailable' });
    await fixture.whenStable();

    expect((fixture.nativeElement as HTMLElement).querySelector('pre')?.textContent).toContain('error');
  });
});
