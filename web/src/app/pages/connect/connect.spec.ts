import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { Connect } from './connect';

const QUERY =
  'response_type=code&client_id=claude&redirect_uri=https%3A%2F%2Fclaude.ai%2Fapi%2Fmcp%2Fauth_callback' +
  '&code_challenge_method=S256&code_challenge=nw4Cig7sk_DT0QSX9Qn-3UKs33fmbbp8bRuv1b5-wXw&state=x';
const CONSENT = '/api/v1/oauth/consent';

describe('Connect', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'connect', component: Connect }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    http.verify();
  });

  /** Opens /connect with the query and returns the page. */
  async function open(): Promise<HTMLElement> {
    harness = await RouterTestingHarness.create();
    await harness.navigateByUrl(`/connect?${QUERY}`);
    return harness.routeNativeElement!;
  }

  /** The query the page sent on, as a plain object. */
  const sentQuery = (url: string) =>
    Object.fromEntries(new URL(url, 'http://x').searchParams.entries());

  it('passes the query on unchanged and names the app', async () => {
    const page = await open();
    const req = http.expectOne((r) => r.url === CONSENT && r.method === 'GET');
    expect(sentQuery(req.request.urlWithParams)).toEqual(
      Object.fromEntries(new URLSearchParams(QUERY).entries()),
    );
    req.flush({ client_name: 'Claude' });
    harness.detectChanges();

    expect(page.textContent).toContain('Claude wants to read your trading data');
    expect(page.querySelector('button')?.textContent).toContain('Approve');
  });

  it('shows why a request is refused, with no Approve button', async () => {
    const page = await open();
    http
      .expectOne((r) => r.url === CONSENT)
      .flush(
        { error: 'redirect URL does not belong to this app' },
        { status: 400, statusText: 'Bad Request' },
      );
    harness.detectChanges();

    expect(page.querySelector('.error')?.textContent).toContain('does not belong');
    expect(page.querySelector('button')).toBeNull();
    expect(page.querySelector('a.button')?.textContent).toContain('Back to the app');
  });

  // Leaving for the returned URL (window.location.assign) is not checked
  // here: the test DOM cannot navigate, and its location cannot be mocked.
  it('approve posts the same query and stays disabled', async () => {
    const page = await open();
    http.expectOne((r) => r.url === CONSENT && r.method === 'GET').flush({ client_name: 'Claude' });
    harness.detectChanges();

    page.querySelector('button')!.click();
    harness.detectChanges();
    expect(page.querySelector('button')?.disabled).toBe(true);

    const post = http.expectOne((r) => r.url === CONSENT && r.method === 'POST');
    expect(post.request.body).toBeNull();
    expect(sentQuery(post.request.urlWithParams)['state']).toBe('x');
    post.flush({ redirect: '#approved' }); // a hash change: the one navigation the test DOM does
    harness.detectChanges();
    expect(page.querySelector('button')?.disabled).toBe(true); // no second code
  });

  it('a failed approve shows the error', async () => {
    const page = await open();
    http.expectOne((r) => r.url === CONSENT && r.method === 'GET').flush({ client_name: 'Claude' });
    harness.detectChanges();

    page.querySelector('button')!.click();
    http
      .expectOne((r) => r.url === CONSENT && r.method === 'POST')
      .flush({ error: 'approve failed' }, { status: 500, statusText: 'Server Error' });
    harness.detectChanges();

    expect(page.querySelector('.error')?.textContent).toContain('approve failed');
    // The request is still valid: Approve can be tried again.
    expect(page.querySelector('button')?.disabled).toBe(false);
  });
});
