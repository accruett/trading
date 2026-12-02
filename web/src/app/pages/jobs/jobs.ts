import { HttpErrorResponse } from '@angular/common/http';
import { Component, DestroyRef, computed, inject, linkedSignal, signal } from '@angular/core';
import { MatSortModule, Sort } from '@angular/material/sort';
import { MatTableModule } from '@angular/material/table';
import { RouterLink } from '@angular/router';

import { apiError } from '../../ui/api-error';
import { formatAge, formatDateTimeIST } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { Polled, pollWith } from '../../ui/poll';
import { sortRows } from '../../ui/sort';
import { JobsService, ServiceJobs } from './jobs.service';

/** How often the list refreshes, so running and last run stay current. */
const POLL_MS = 5_000;

/**
 * How long Run now stays disabled after a 202: the job sets its running flag
 * a moment after the API answers, so the next list may still show it idle.
 */
export const STARTING_MS = 5_000;

/** How long the "Started …" line stays up. */
export const NOTICE_MS = 10_000;

/** One table row: a job and the binary it runs in. */
interface JobRow {
  key: string;
  service: string;
  name: string;
  schedule: string;
  running: boolean;
  lastRun?: string;
  nextRun?: string;
}

/** /observability/jobs: every binary's scheduled jobs; run one now. */
@Component({
  selector: 'app-jobs',
  imports: [PageHeader, Loading, MatTableModule, MatSortModule, RouterLink],
  templateUrl: './jobs.html',
  styleUrl: './jobs.scss',
})
export class Jobs {
  private readonly svc = inject(JobsService);
  private readonly timers = new Set<ReturnType<typeof setTimeout>>();

  /** Bumped after a run request, so the list reloads at once instead of at the next poll. */
  private readonly refresh = signal(0);
  protected readonly list = pollWith(this.refresh, () => this.svc.list(), POLL_MS);

  /** The last list that loaded: a failed refresh shows its error above it. */
  protected readonly services = linkedSignal<
    Polled<{ services: ServiceJobs[] }> | undefined,
    ServiceJobs[] | undefined
  >({
    source: this.list,
    computation: (r, prev) => r?.data?.services ?? prev?.value,
  });

  /** Keys (service/name) of run requests on their way or just started. */
  protected readonly pending = signal<ReadonlySet<string>>(new Set());
  protected readonly notice = signal('');
  protected readonly error = signal('');

  protected readonly columns = [
    'service',
    'name',
    'schedule',
    'state',
    'last_run',
    'next_run',
    'actions',
  ];
  protected readonly sort = signal<Sort>({ active: '', direction: '' });

  /** Services that did not answer: their jobs are unknown. */
  protected readonly unreachable = computed(() =>
    (this.services() ?? []).filter((s) => !s.reachable).map((s) => s.service),
  );

  /** Every service answered, so an empty table means there are no jobs. */
  protected readonly allAnswered = computed(() => this.unreachable().length === 0);

  protected readonly rows = computed(() => {
    const rows = (this.services() ?? []).flatMap((s) =>
      s.jobs.map((j): JobRow => ({
        key: `${s.service}/${j.name}`,
        service: s.service,
        name: j.name,
        schedule: j.schedule,
        running: j.running,
        lastRun: j.last_run,
        nextRun: j.next_run,
      })),
    );
    return sortRows(rows, this.sort(), (r, col) => {
      switch (col) {
        case 'state':
          return Number(r.running);
        case 'last_run':
          return r.lastRun ? Date.parse(r.lastRun) : 0;
        case 'next_run':
          return r.nextRun ? Date.parse(r.nextRun) : Number.MAX_SAFE_INTEGER;
        default:
          return r[col as 'service' | 'name' | 'schedule'];
      }
    });
  });

  /** Asks the job's binary to start it now; the list shows it running on reload. */
  protected run(r: JobRow): void {
    this.setPending(r.key, true);
    this.notice.set('');
    this.error.set('');
    this.svc.run(r.service, r.name).subscribe({
      next: () => {
        // Stays disabled until the list can show it running.
        this.after(STARTING_MS, () => this.setPending(r.key, false));
        const notice = `Started ${r.name} on ${r.service}.`;
        this.notice.set(notice);
        this.after(NOTICE_MS, () => this.notice.update((n) => (n === notice ? '' : n)));
        this.refresh.update((n) => n + 1);
      },
      error: (err: HttpErrorResponse) => {
        this.setPending(r.key, false);
        this.error.set(`${r.name} on ${r.service}: ${apiError(err, 'run failed')}`);
        this.refresh.update((n) => n + 1);
      },
    });
  }

  constructor() {
    inject(DestroyRef).onDestroy(() => this.timers.forEach(clearTimeout));
  }

  /** Runs fn after ms unless the page is gone by then. */
  private after(ms: number, fn: () => void): void {
    const t = setTimeout(() => {
      this.timers.delete(t);
      fn();
    }, ms);
    this.timers.add(t);
  }

  private setPending(key: string, on: boolean): void {
    this.pending.update((set) => {
      const next = new Set(set);
      if (on) {
        next.add(key);
      } else {
        next.delete(key);
      }
      return next;
    });
  }

  protected readonly age = formatAge;
  protected readonly dateTime = formatDateTimeIST;
  protected readonly trackByKey = (_: number, r: JobRow): string => r.key;
}
