import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';

import { background } from '../../core/progress/progress';

/** One scheduled job of a binary. Times are ISO with an offset; absent when unset. */
export interface Job {
  name: string;
  /** "cron 0 3 * * *", "on start · cron 0 16 * * 1-5", "every 15s", "once on start". */
  schedule: string;
  running: boolean;
  last_run?: string;
  next_run?: string;
}

/** One binary's jobs; reachable is false when it did not answer (down). */
export interface ServiceJobs {
  service: string;
  reachable: boolean;
  jobs: Job[];
}

/** Talks to /api/v1/system/jobs: every binary's scheduled jobs, and run one now. */
@Injectable({ providedIn: 'root' })
export class JobsService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/system/jobs';

  /** Polled, so a background() call: no progress bar. */
  list(): Observable<{ services: ServiceJobs[] }> {
    return this.http.get<{ services: ServiceJobs[] }>(this.base, { context: background() });
  }

  /** Starts the job now; the API answers 202 without waiting, 409 if it is running. */
  run(service: string, name: string): Observable<void> {
    return this.http.post<void>(
      `${this.base}/${encodeURIComponent(service)}/${encodeURIComponent(name)}/run`,
      null,
    );
  }
}
