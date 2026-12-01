import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import {
  BrokerAccountList,
  BrokerAccountsService,
  BrokerSessionList,
} from './broker-accounts.service';

describe('BrokerAccountsService', () => {
  let svc: BrokerAccountsService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    svc = TestBed.inject(BrokerAccountsService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('list gets the accounts', () => {
    const body: BrokerAccountList = {
      supported: ['zerodha'],
      accounts: [
        {
          broker: 'zerodha',
          api_key: 'k',
          market_data: true,
          updated_at: '2026-11-02T04:30:00Z',
        },
      ],
    };
    let got: BrokerAccountList | undefined;
    svc.list().subscribe((l) => (got = l));
    const req = http.expectOne('/api/v1/broker-accounts');
    expect(req.request.method).toBe('GET');
    req.flush(body);
    expect(got).toEqual(body);
  });

  it('save puts the key and secret', () => {
    svc.save('zerodha', 'key', 'secret').subscribe();
    const req = http.expectOne('/api/v1/broker-accounts/zerodha');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ api_key: 'key', api_secret: 'secret' });
    req.flush(null, { status: 204, statusText: 'No Content' });
  });

  it('remove deletes the broker', () => {
    svc.remove('zerodha').subscribe();
    const req = http.expectOne('/api/v1/broker-accounts/zerodha');
    expect(req.request.method).toBe('DELETE');
    req.flush(null, { status: 204, statusText: 'No Content' });
  });

  it('useForMarketData puts to the market-data route', () => {
    svc.useForMarketData('zerodha').subscribe();
    const req = http.expectOne('/api/v1/broker-accounts/zerodha/market-data');
    expect(req.request.method).toBe('PUT');
    req.flush(null, { status: 204, statusText: 'No Content' });
  });

  it('sessions gets the connection states', () => {
    const body: BrokerSessionList = {
      sessions: [
        {
          broker: 'zerodha',
          state: 'connected',
          account_id: 'AB1234',
          account_name: 'Test',
          expires_at: '2026-11-04T00:30:00Z',
        },
      ],
    };
    let got: BrokerSessionList | undefined;
    svc.sessions().subscribe((l) => (got = l));
    const req = http.expectOne('/api/v1/broker-sessions');
    expect(req.request.method).toBe('GET');
    req.flush(body);
    expect(got).toEqual(body);
  });

  it('disconnect deletes the session', () => {
    svc.disconnect('zerodha').subscribe();
    const req = http.expectOne('/api/v1/broker-sessions/zerodha');
    expect(req.request.method).toBe('DELETE');
    req.flush(null, { status: 204, statusText: 'No Content' });
  });

  it('loginUrl encodes the broker', () => {
    expect(svc.loginUrl('zerodha')).toBe('/api/v1/broker-sessions/zerodha/login');
    expect(svc.loginUrl('a/b')).toBe('/api/v1/broker-sessions/a%2Fb/login');
  });
});
