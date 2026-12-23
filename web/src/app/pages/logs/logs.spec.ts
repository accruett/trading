import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { Logs, formatAttrs } from './logs';
import { LogRecord } from './logs.service';

describe('Logs', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'observability/logs', component: Logs }]),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const tick = () => new Promise((r) => setTimeout(r)); // lets the first poll request go out

  /** The pending logs request: its query parameters, answered with logs. */
  function answer(logs: LogRecord[]): Record<string, string> {
    const req = http.expectOne((r) => r.url === '/api/v1/system/logs');
    const params = Object.fromEntries(
      req.request.params.keys().map((k) => [k, req.request.params.get(k) ?? '']),
    );
    req.flush({ logs });
    return params;
  }

  async function open(): Promise<RouterTestingHarness> {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/observability/logs', Logs);
    harness.detectChanges();
    await tick();
    return harness;
  }

  const record: LogRecord = {
    time: '2026-11-28T06:12:07.045Z',
    service: 'marketd',
    level: 'WARN',
    msg: 'nats disconnected',
    attrs: { version: 'v1.2.3', component: 'nats-client', err: 'EOF' },
  };

  it('asks for the newest info-or-above records and shows them in IST', async () => {
    const harness = await open();
    expect(answer([record])).toEqual({ level: 'info', limit: '500' });
    harness.detectChanges();

    const el = harness.routeNativeElement as HTMLElement;
    const cells = [...el.querySelectorAll('tbody td')].map((td) => td.textContent?.trim());
    expect(cells).toEqual([
      '28 Nov, 11:42:07.045',
      'marketd',
      'WARN',
      'nats disconnected',
      'component=nats-client err=EOF',
    ]);
    expect(el.querySelector('tbody .pill')?.classList).toContain('warn');
  });

  it('searches after a pause in typing', async () => {
    const harness = await open();
    answer([]);
    harness.detectChanges();

    const input = (harness.routeNativeElement as HTMLElement).querySelector(
      'input[name=q]',
    ) as HTMLInputElement;
    input.value = 'ki';
    input.dispatchEvent(new Event('input'));
    input.value = '  kite ';
    input.dispatchEvent(new Event('input'));
    await tick();
    http.expectNone((r) => r.url === '/api/v1/system/logs');
    await new Promise((r) => setTimeout(r, 450));
    expect(answer([])).toEqual({ level: 'info', limit: '500', q: 'kite' });
  });

  it('asks for records up to the end of the picked IST day', async () => {
    const harness = await open();
    answer([]);
    const page = harness.routeDebugElement?.componentInstance as {
      day: { set(v: Date | null): void };
    };
    page.day.set(new Date(2026, 10, 28));
    harness.detectChanges();
    await tick();
    expect(answer([])['before']).toBe('2026-11-28T18:30:00.000Z');
  });

  it('shows the API error', async () => {
    const harness = await open();
    http
      .expectOne((r) => r.url === '/api/v1/system/logs')
      .flush({ error: 'failed to load logs' }, { status: 500, statusText: 'Server Error' });
    harness.detectChanges();
    expect((harness.routeNativeElement as HTMLElement).textContent).toContain(
      'failed to load logs',
    );
  });

  it('shows all attributes of a clicked row, and hides them again', async () => {
    const harness = await open();
    answer([record]);
    harness.detectChanges();
    const el = harness.routeNativeElement as HTMLElement;
    const click = (selector: string) => {
      el.querySelector<HTMLElement>(selector)?.click();
      harness.detectChanges();
    };
    click('td.mat-column-msg');
    expect([...el.querySelectorAll('dd')].map((d) => d.textContent)).toEqual([
      'v1.2.3',
      'nats-client',
      'EOF',
    ]);
    click('button.toggle');
    expect(el.querySelector('dl')).toBeNull();
  });

  it('says when nothing matches', async () => {
    const harness = await open();
    answer([]);
    harness.detectChanges();
    expect((harness.routeNativeElement as HTMLElement).textContent).toContain(
      'No records match these filters.',
    );
  });

  it('keeps the last records when a refresh fails', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'setInterval'] });
    try {
      const harness = await RouterTestingHarness.create();
      await harness.navigateByUrl('/observability/logs', Logs);
      harness.detectChanges();
      await vi.advanceTimersByTimeAsync(0);
      answer([record]);
      await vi.advanceTimersByTimeAsync(5_000);
      http
        .expectOne((r) => r.url === '/api/v1/system/logs')
        .flush({ error: 'failed to load logs' }, { status: 500, statusText: 'Server Error' });
      harness.detectChanges();
      const el = harness.routeNativeElement as HTMLElement;
      expect(el.textContent).toContain('failed to load logs');
      expect(el.querySelectorAll('tbody tr.mat-mdc-row').length).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it('offers a service seen in the rows', async () => {
    const harness = await open();
    answer([{ ...record, service: 'guardian' }]);
    harness.detectChanges();
    const logs = harness.routeDebugElement?.componentInstance as { services: () => string[] };
    expect(logs.services()).toEqual(['natsd', 'marketd', 'trader', 'engine', 'guardian']);
  });

  it('shows attrs as key=value without version', () => {
    expect(formatAttrs({ version: 'dev', n: 3, ok: true, s: 'x y' })).toBe('n=3 ok=true s=x y');
    expect(formatAttrs({})).toBe('');
  });
});
