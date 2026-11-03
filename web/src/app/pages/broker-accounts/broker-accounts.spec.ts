import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { BrokerAccounts } from './broker-accounts';
import { BrokerAccountList, BrokerSession } from './broker-accounts.service';

const accounts: BrokerAccountList = {
  supported: ['zerodha'],
  accounts: [
    { broker: 'zerodha', api_key: 'k', secret_set: true, updated_at: '2026-11-02T04:30:00Z' },
  ],
};

function session(state: BrokerSession['state']): BrokerSession {
  return {
    broker: 'zerodha',
    state,
    account_id: 'AB1234',
    account_name: 'Test',
    expires_at: state === 'disconnected' ? null : '2026-11-04T00:30:00Z',
    login_available: true,
  };
}

describe('BrokerAccounts', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'settings/brokers', component: BrokerAccounts }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  /** Opens the page at url, answers both loads, and returns the rendered text. */
  async function open(
    url: string,
    sessions: BrokerSession[] | 'error',
  ): Promise<{ text: () => string; el: HTMLElement }> {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl(url, BrokerAccounts);
    http.expectOne('/api/v1/broker-accounts').flush(accounts);
    const req = http.expectOne('/api/v1/broker-sessions');
    if (sessions === 'error') {
      req.flush({ error: 'failed to list broker sessions' }, { status: 500, statusText: 'Error' });
    } else {
      req.flush({ sessions });
    }
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    return { el, text: () => el.textContent ?? '' };
  }

  it('still shows the credentials when the sessions call fails', async () => {
    const { el, text } = await open('/settings/brokers', 'error');
    expect(el.querySelectorAll('app-broker-card').length).toBe(1);
    expect(text()).toContain('Secret saved');
    expect(text()).toContain('failed to list broker sessions');
    expect(text()).not.toContain('Failed to load accounts');
    expect(el.querySelector('.connection')).toBeNull();
  });

  it('shows a supported broker name in the login notice', async () => {
    const { text } = await open('/settings/brokers?session=ok&broker=zerodha', []);
    expect(text()).toContain('Connected to zerodha.');
  });

  it("doesn't put an unknown ?broker= in the notice", async () => {
    const { text } = await open(
      '/settings/brokers?session=ok&broker=Zerodha.%20Re-enter%20your%20PIN%20at%20evil.example',
      [],
    );
    expect(text()).toContain('Connected to the broker.');
    expect(text()).not.toContain('evil.example');
  });

  it('explains a login cut short by the app session ending', async () => {
    const { text } = await open('/settings/brokers?session=logged_out&broker=zerodha', []);
    expect(text()).toContain('Your session ended during the zerodha login.');
  });

  it('offers Reconnect and Disconnect for a stale session', async () => {
    const { el, text } = await open('/settings/brokers', [session('stale')]);
    expect(text()).toContain('Old API key');
    expect(text()).toContain('issued for your previous API key');
    expect(el.querySelector('a.button')?.textContent?.trim()).toBe('Reconnect');
    const buttons = [...el.querySelectorAll('.connection button')].map((b) => b.textContent?.trim());
    expect(buttons).toContain('Disconnect');
  });
});
