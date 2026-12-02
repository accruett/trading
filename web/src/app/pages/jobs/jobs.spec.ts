import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { Jobs, NOTICE_MS, STARTING_MS } from './jobs';
import { ServiceJobs } from './jobs.service';

const LIST = '/api/v1/system/jobs';
const RUN = '/api/v1/system/jobs/marketd/candle-history/run';

/** marketd with one idle job, trader down. */
function services(running = false): ServiceJobs[] {
  return [
    {
      service: 'marketd',
      reachable: true,
      jobs: [
        {
          name: 'candle-history',
          schedule: 'on start · cron 0 16 * * 1-5',
          running,
          last_run: '2026-12-02T10:30:00Z',
          next_run: '2026-12-03T10:30:00Z',
        },
      ],
    },
    { service: 'trader', reachable: false, jobs: [] },
  ];
}

describe('Jobs', () => {
  let http: HttpTestingController;
  let harness: RouterTestingHarness;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'observability/jobs', component: Jobs }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    vi.useRealTimers();
    http.verify();
  });

  /** Lets the timers and effects that send the next request run. */
  const settle = async () => {
    harness.detectChanges();
    await vi.advanceTimersByTimeAsync(0);
  };

  /** Opens the page (with fake timers) and answers the first list request. */
  async function open(list: ServiceJobs[]): Promise<HTMLElement> {
    vi.useFakeTimers({ toFake: ['setTimeout', 'setInterval', 'clearTimeout', 'clearInterval'] });
    harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/observability/jobs', Jobs);
    await settle();
    http.expectOne(LIST).flush({ services: list });
    harness.detectChanges();
    return harness.routeNativeElement as HTMLElement;
  }

  const button = (el: HTMLElement) => el.querySelector('tbody button') as HTMLButtonElement;

  it('lists the jobs and names a service that did not answer', async () => {
    const el = await open(services());
    const cells = [...el.querySelectorAll('tbody td')].map((td) => td.textContent?.trim());
    expect(cells.slice(0, 4)).toEqual([
      'marketd',
      'candle-history',
      'on start · cron 0 16 * * 1-5',
      'idle',
    ]);
    expect(el.textContent).toContain('trader is not reachable');
    expect(button(el).disabled).toBe(false);
  });

  it('disables Run now while the job runs', async () => {
    const el = await open(services(true));
    expect(el.querySelector('tbody .pill.warn')?.textContent?.trim()).toBe('running');
    expect(button(el).disabled).toBe(true);
  });

  it('says there are no jobs when every service answered with none', async () => {
    const el = await open([{ service: 'marketd', reachable: true, jobs: [] }]);
    expect(el.querySelector('tbody')?.textContent).toContain('No scheduled jobs.');
  });

  it('says no service answered when none did', async () => {
    const el = await open([{ service: 'marketd', reachable: false, jobs: [] }]);
    expect(el.querySelector('tbody')?.textContent).toContain('no service answered');
  });

  it('run starts the job, keeps the button off until it can show running, then clears', async () => {
    const el = await open(services());
    button(el).click();
    http
      .expectOne({ method: 'POST', url: RUN })
      .flush(null, { status: 202, statusText: 'Accepted' });
    await settle();
    http.expectOne(LIST).flush({ services: services() }); // reload: not running yet
    harness.detectChanges();
    expect(el.textContent).toContain('Started candle-history on marketd.');
    expect(button(el).disabled).toBe(true);

    await vi.advanceTimersByTimeAsync(STARTING_MS);
    http.match(LIST).forEach((r) => r.flush({ services: services() })); // the 5 s poll
    harness.detectChanges();
    expect(button(el).disabled).toBe(false);

    await vi.advanceTimersByTimeAsync(NOTICE_MS);
    http.match(LIST).forEach((r) => r.flush({ services: services() }));
    harness.detectChanges();
    expect(el.textContent).not.toContain('Started candle-history');
  });

  it('shows why a run was refused and enables the button again', async () => {
    const el = await open(services());
    button(el).click();
    http
      .expectOne({ method: 'POST', url: RUN })
      .flush({ error: 'job is already running' }, { status: 409, statusText: 'Conflict' });
    await settle();
    http.expectOne(LIST).flush({ services: services() });
    harness.detectChanges();
    expect(el.textContent).toContain('candle-history on marketd: job is already running');
    expect(button(el).disabled).toBe(false);
  });

  it('shows when the service is unreachable', async () => {
    const el = await open(services());
    button(el).click();
    http
      .expectOne({ method: 'POST', url: RUN })
      .flush({ error: 'marketd is not reachable' }, { status: 502, statusText: 'Bad Gateway' });
    await settle();
    http.expectOne(LIST).flush({ services: services() });
    harness.detectChanges();
    expect(el.textContent).toContain('candle-history on marketd: marketd is not reachable');
  });

  it('keeps the last jobs when a refresh fails', async () => {
    const el = await open(services());
    await vi.advanceTimersByTimeAsync(5_000);
    http.expectOne(LIST).flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
    harness.detectChanges();
    expect(el.textContent).toContain('boom');
    expect(el.querySelectorAll('tbody tr.mat-mdc-row').length).toBe(1);
  });
});
