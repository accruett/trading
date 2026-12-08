import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { ConnectedApps } from './connected-apps';

const url = '/api/v1/oauth/connections';
const claude = { client_id: 'claude', name: 'Claude', connected_at: '2026-12-08T11:30:00Z' };

describe('ConnectedApps', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<ConnectedApps>;
  let el: HTMLElement;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(ConnectedApps);
    el = fixture.nativeElement as HTMLElement;
  });

  afterEach(() => {
    vi.restoreAllMocks();
    http.verify();
  });

  it('lists an app and disconnects it', () => {
    http.expectOne(url).flush([claude]);
    fixture.detectChanges();
    expect(el.textContent).toContain('Claude');
    expect(el.textContent).toContain('08 Dec 2026, 17:00 IST');

    vi.spyOn(window, 'confirm').mockReturnValue(true);
    el.querySelector<HTMLButtonElement>('button.danger')?.click();
    const req = http.expectOne(`${url}/claude`);
    expect(req.request.method).toBe('DELETE');
    req.flush(null, { status: 204, statusText: 'No Content' });
    http.expectOne(url).flush([]);
    fixture.detectChanges();
    expect(el.textContent).toContain('No app is connected');
    expect(el.textContent).toContain('/api/v1/mcp');
  });

  it('keeps the app when the confirm is cancelled', () => {
    http.expectOne(url).flush([claude]);
    fixture.detectChanges();
    vi.spyOn(window, 'confirm').mockReturnValue(false);
    el.querySelector<HTMLButtonElement>('button.danger')?.click();
    http.expectNone(`${url}/claude`);
  });

  it('says OAuth is off when the server has no such route', () => {
    http.expectOne(url).flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });
    fixture.detectChanges();
    expect(el.textContent).toContain('PUBLIC_URL');
    expect(el.querySelector('.error')).toBeNull();
  });
});
