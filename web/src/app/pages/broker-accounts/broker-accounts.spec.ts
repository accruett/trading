import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { toast } from '../../testing/feedback';
import { BrokerAccounts } from './broker-accounts';
import { BrokerAccountList, BrokerSession } from './broker-accounts.service';

const accounts: BrokerAccountList = {
  supported: ['zerodha'],
  accounts: [
    { broker: 'zerodha', api_key: 'k', market_data: true, updated_at: '2026-11-02T04:30:00Z' },
  ],
};

function session(state: BrokerSession['state']): BrokerSession {
  return {
    broker: 'zerodha',
    state,
    account_id: 'AB1234',
    account_name: 'Test',
    expires_at: state === 'disconnected' ? null : '2026-11-04T00:30:00Z',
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
    list: BrokerAccountList = accounts,
  ): Promise<{ text: () => string; el: HTMLElement }> {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl(url, BrokerAccounts);
    http.expectOne('/api/v1/broker-accounts').flush(list);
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

  it('shows the redirect URL to register with the broker', async () => {
    const { el } = await open('/settings/brokers', []);
    expect(el.querySelector('.redirect code')?.textContent?.trim()).toBe(
      `${window.location.origin}/api/v1/broker-sessions/zerodha/callback`,
    );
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

  it('says the secret is missing when Save is pressed without one', async () => {
    const { el } = await open('/settings/brokers', []);
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await new Promise((r) => setTimeout(r));
    expect(el.querySelector('mat-error')?.textContent).toBe('Enter the API secret');
  });

  it('saves new credentials without then marking the emptied secret as missing', async () => {
    const { el } = await open('/settings/brokers', []);
    const secret = el.querySelector<HTMLInputElement>('input[type=password]')!;
    secret.value = 's';
    secret.dispatchEvent(new Event('input'));
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    http
      .expectOne({ method: 'PUT', url: '/api/v1/broker-accounts/zerodha' })
      .flush(null, { status: 204, statusText: 'No Content' });
    http.expectOne('/api/v1/broker-accounts').flush(accounts);
    http.expectOne('/api/v1/broker-sessions').flush({ sessions: [] });
    await new Promise((r) => setTimeout(r));
    expect(toast()).toContain('Saved the zerodha credentials.');
    expect(secret.value).toBe('');
    expect(el.querySelector('mat-error')).toBeNull();
  });

  it('marks the market-data account', async () => {
    const { el, text } = await open('/settings/brokers', []);
    expect(text()).toContain('Market data');
    expect(el.querySelector('.market-data button')).toBeNull();
  });

  it('offers to use another account for market data', async () => {
    const other: BrokerAccountList = {
      ...accounts,
      accounts: [{ ...accounts.accounts[0], market_data: false }],
    };
    const { el } = await open('/settings/brokers', [], other);
    expect(el.querySelector('.market-data button')?.textContent?.trim()).toBe(
      'Use for market data',
    );
  });

  it('offers Reconnect and Disconnect for an expired session', async () => {
    const { el, text } = await open('/settings/brokers', [session('expired')]);
    expect(text()).toContain('Expired');
    expect(el.querySelector('a.button')?.textContent?.trim()).toBe('Reconnect');
    const buttons = [...el.querySelectorAll('.connection button')].map((b) =>
      b.textContent?.trim(),
    );
    expect(buttons).toContain('Disconnect');
  });
});
