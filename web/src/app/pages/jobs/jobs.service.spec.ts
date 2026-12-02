import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { JobsService, ServiceJobs } from './jobs.service';

describe('JobsService', () => {
  let svc: JobsService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    svc = TestBed.inject(JobsService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('list gets every service', () => {
    const services: ServiceJobs[] = [
      { service: 'marketd', reachable: false, jobs: [] },
      {
        service: 'trader',
        reachable: true,
        jobs: [{ name: 'heartbeat', schedule: 'every 15s', running: false }],
      },
    ];
    let got: ServiceJobs[] = [];
    svc.list().subscribe((r) => (got = r.services));
    const req = http.expectOne('/api/v1/system/jobs');
    expect(req.request.method).toBe('GET');
    req.flush({ services });
    expect(got).toEqual(services);
  });

  it('run posts to the service and job', () => {
    svc.run('marketd', 'candle-history').subscribe();
    const req = http.expectOne('/api/v1/system/jobs/marketd/candle-history/run');
    expect(req.request.method).toBe('POST');
    req.flush(null, { status: 202, statusText: 'Accepted' });
  });
});
