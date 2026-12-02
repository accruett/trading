import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { ProgressService, SHOW_AFTER_MS, background, progressInterceptor } from './progress';

describe('progress', () => {
  let http: HttpClient;
  let backend: HttpTestingController;
  let progress: ProgressService;

  beforeEach(() => {
    vi.useFakeTimers();
    TestBed.configureTestingModule({
      providers: [
        provideHttpClient(withInterceptors([progressInterceptor])),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpClient);
    backend = TestBed.inject(HttpTestingController);
    progress = TestBed.inject(ProgressService);
  });

  afterEach(() => {
    backend.verify();
    vi.useRealTimers();
  });

  it('shows only once a call has run for SHOW_AFTER_MS', () => {
    http.get('/a').subscribe();
    vi.advanceTimersByTime(SHOW_AFTER_MS - 1);
    expect(progress.visible()).toBe(false);
    vi.advanceTimersByTime(1);
    expect(progress.visible()).toBe(true);
    backend.expectOne('/a').flush({});
    expect(progress.visible()).toBe(false);
  });

  it('never shows for a call that finishes early', () => {
    http.get('/a').subscribe();
    backend.expectOne('/a').flush({});
    vi.advanceTimersByTime(SHOW_AFTER_MS);
    expect(progress.visible()).toBe(false);
  });

  it('stays until the last call ends, errors included', () => {
    http.get('/a').subscribe({ error: () => undefined });
    http.get('/b').subscribe();
    vi.advanceTimersByTime(SHOW_AFTER_MS);
    backend.expectOne('/a').flush({}, { status: 500, statusText: 'Server Error' });
    expect(progress.visible()).toBe(true);
    backend.expectOne('/b').flush({});
    expect(progress.visible()).toBe(false);
  });

  it('ignores background calls', () => {
    http.get('/poll', { context: background() }).subscribe();
    vi.advanceTimersByTime(SHOW_AFTER_MS);
    expect(progress.visible()).toBe(false);
    backend.expectOne('/poll').flush({});
  });
});
