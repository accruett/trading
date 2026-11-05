import { provideHttpClient, withInterceptors } from '@angular/common/http';
import {
  HttpTestingController,
  TestRequest,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { routes } from './app.routes';
import { authInterceptor } from './core/auth/auth.interceptor';

/** Waits (a few macrotasks) for the router to issue a request, then returns it. */
async function nextRequest(http: HttpTestingController, url: string): Promise<TestRequest> {
  for (let i = 0; i < 20; i++) {
    const [req] = http.match(url);
    if (req) {
      return req;
    }
    await new Promise((r) => setTimeout(r));
  }
  return http.expectOne(url); // fails with Angular's usual message
}

describe('App routing', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes),
        // real HttpClient, but requests go to a fake backend we control
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify()); // fail if a request was made that the test didn't expect

  it('redirects to /login when not logged in', async () => {
    const harness = await RouterTestingHarness.create();
    const nav = harness.navigateByUrl('/settings/brokers');
    (await nextRequest(http, '/api/v1/auth/me')).flush(
      { error: 'unauthorized' },
      { status: 401, statusText: 'Unauthorized' },
    );
    await nav;

    const page = harness.fixture.nativeElement as HTMLElement;
    expect(page.querySelector('input[type=password]')).toBeTruthy();
    expect(page.querySelector('header')).toBeNull(); // login is outside the shell
  });

  it('shows the shell, system and ticker status when logged in', async () => {
    const harness = await RouterTestingHarness.create();
    const nav = harness.navigateByUrl('/');
    (await nextRequest(http, '/api/v1/auth/me')).flush({
      id: 1,
      email: 'you@example.com',
      name: 'You',
    });
    await nav;
    (await nextRequest(http, '/api/v1/system/status')).flush({ version: 'v1.2.3', services: [] });
    (await nextRequest(http, '/api/v1/market/ticker')).flush({
      ticker: { source: 'kite', state: 'idle' },
    });
    await harness.fixture.whenStable();

    const page = harness.fixture.nativeElement as HTMLElement;
    expect(page.querySelector('header')?.textContent).toContain('you@example.com');
    const cards = page.querySelectorAll('pre');
    expect(cards[0]?.textContent).toContain('v1.2.3');
    expect(cards[1]?.textContent).toContain('idle');
  });
});
