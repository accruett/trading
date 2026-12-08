import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { authInterceptor } from './auth.interceptor';

@Component({ template: '' })
class Blank {}

describe('authInterceptor', () => {
  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: '**', component: Blank }]),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
      ],
    });
  });

  // A session that expires on /connect must not lose the OAuth request.
  it('a 401 goes to /login with the current page as returnUrl', async () => {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/connect?client_id=claude&state=x');

    TestBed.inject(HttpClient)
      .post('/api/v1/oauth/consent', null)
      .subscribe({ error: () => undefined });
    TestBed.inject(HttpTestingController)
      .expectOne('/api/v1/oauth/consent')
      .flush({ error: 'unauthorized' }, { status: 401, statusText: 'Unauthorized' });
    await harness.fixture.whenStable();

    const url = TestBed.inject(Router).parseUrl(TestBed.inject(Router).url);
    expect(url.root.children['primary']?.segments.map((s) => s.path)).toEqual(['login']);
    expect(url.queryParams['returnUrl']).toBe('/connect?client_id=claude&state=x');
  });
});
