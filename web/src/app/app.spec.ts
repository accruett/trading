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

  it('shows the sidebar and the overview when logged in', async () => {
    const harness = await RouterTestingHarness.create();
    const nav = harness.navigateByUrl('/');
    (await nextRequest(http, '/api/v1/auth/me')).flush({
      id: 1,
      email: 'you@example.com',
      name: 'You',
    });
    await nav;
    (await nextRequest(http, '/api/v1/system/status')).flush({
      version: 'v1.2.3',
      commit: 'abc',
      services: [
        {
          service: 'marketd',
          instance: 'host-a',
          version: 'v1.2.3',
          started_at: '2026-11-28T03:00:00Z',
          last_seen_at: new Date().toISOString(),
          alive: true,
        },
      ],
    });
    (await nextRequest(http, '/api/v1/market/ticker')).flush({
      ticker: { state: 'streaming', alive: true, tokens: 12, session_ticks: 1500 },
    });
    (await nextRequest(http, '/api/v1/broker-sessions')).flush({ sessions: [] });
    await harness.fixture.whenStable();

    const page = harness.fixture.nativeElement as HTMLElement;
    expect(page.querySelector('nav')?.textContent).toContain('you@example.com');
    expect(page.querySelector('h1')?.textContent).toBe('Overview');
    expect(page.textContent).toContain('marketd');
    expect(page.textContent).toContain('streaming');
    expect(page.textContent).toContain('1,500');
  });

  it('opens the planned page for a nav item without a page', async () => {
    const harness = await RouterTestingHarness.create();
    const nav = harness.navigateByUrl('/observability/traces');
    (await nextRequest(http, '/api/v1/auth/me')).flush({ id: 1, email: 'a@b.c', name: 'A' });
    await nav;
    await harness.fixture.whenStable();

    const page = harness.fixture.nativeElement as HTMLElement;
    expect(page.querySelector('h1')?.textContent).toBe('Traces');
    expect(page.textContent).toContain('It needs a traces API.');
  });
});
