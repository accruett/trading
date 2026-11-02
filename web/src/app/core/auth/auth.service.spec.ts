import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { AuthService } from './auth.service';

describe('AuthService', () => {
  let auth: AuthService;
  let http: HttpTestingController;
  const user = { id: 1, email: 'you@example.com', name: 'You' };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    auth = TestBed.inject(AuthService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('login posts the credentials and sets user', () => {
    auth.login('you@example.com', 'secret').subscribe();
    const req = http.expectOne('/api/v1/auth/login');
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ email: 'you@example.com', password: 'secret' });
    req.flush(user);
    expect(auth.user()).toEqual(user);
  });

  it('failed login leaves user empty', () => {
    auth.login('you@example.com', 'wrong').subscribe({ error: () => undefined });
    http
      .expectOne('/api/v1/auth/login')
      .flush({ error: 'invalid email or password' }, { status: 401, statusText: 'Unauthorized' });
    expect(auth.user()).toBeNull();
  });

  it('me sets user', () => {
    auth.me().subscribe();
    http.expectOne('/api/v1/auth/me').flush(user);
    expect(auth.user()).toEqual(user);
  });

  it('logout clears user', () => {
    auth.user.set(user);
    auth.logout().subscribe();
    const req = http.expectOne('/api/v1/auth/logout');
    expect(req.request.method).toBe('POST');
    req.flush(null, { status: 204, statusText: 'No Content' });
    expect(auth.user()).toBeNull();
  });
});
