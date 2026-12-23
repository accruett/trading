import { Component, computed, inject, linkedSignal, signal } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatTableModule } from '@angular/material/table';
import { debounceTime, map } from 'rxjs';

import { formatLogTimeIST, istToRFC3339 } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { Polled, pollWith } from '../../ui/poll';
import { isRowClick } from '../../ui/row-click';
import { UpToPicker, upTo } from '../../ui/up-to-picker/up-to-picker';
import { LEVELS, Level, LogFilters, LogRecord, LogsService } from './logs.service';

/** The binaries that publish logs today; any other service seen in the rows is added. */
const SERVICES = ['natsd', 'marketd', 'trader', 'engine'];

/** Newest records shown; narrow the filters (or set Up to) to see others. */
const LIMIT = 500;

const REFRESH_MS = 5_000;

/** Wait after the last keystroke before searching: a search scans up to 7 days. */
const SEARCH_DEBOUNCE_MS = 400;

/** A record ready to show. */
interface Row {
  /** Tells records apart, and stays the same across refreshes. */
  key: string;
  time: string;
  service: string;
  level: string;
  /** pill colour: bad for ERROR, warn for WARN */
  tone: string;
  msg: string;
  /** "key=value ..." without version (the same on every record of a build). */
  attrs: string;
  /** Every attribute, for the opened row. */
  all: { key: string; value: string }[];
}

/** /observability/logs: every binary's log records of the last 7 days, newest first. */
@Component({
  selector: 'app-logs',
  imports: [
    PageHeader,
    Loading,
    MatTableModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
    UpToPicker,
  ],
  templateUrl: './logs.html',
  styleUrl: './logs.scss',
})
export class Logs {
  private readonly logs = inject(LogsService);

  protected readonly levels = LEVELS;
  protected readonly limit = LIMIT;

  protected readonly service = signal('');
  protected readonly level = signal<Level>('info');
  /** What is typed in the search box; applied after a pause. */
  protected readonly search = signal('');
  private readonly appliedSearch = toSignal(
    toObservable(this.search).pipe(
      debounceTime(SEARCH_DEBOUNCE_MS),
      map((q) => q.trim()),
    ),
    { initialValue: '' },
  );
  /** Up to date: records up to and including that day, or the latest without one. */
  protected readonly day = signal<Date | null>(null);
  /** Up to time on that day, read as IST; the end of the day without one. */
  protected readonly time = signal<Date | null>(null);

  private readonly filters = computed((): LogFilters => ({
    service: this.service(),
    level: this.level(),
    q: this.appliedSearch(),
    before: istToRFC3339(upTo(this.day(), this.time())),
    limit: LIMIT,
  }));

  protected readonly result = pollWith(this.filters, (f) => this.logs.list(f), REFRESH_MS);

  protected readonly columns = ['time', 'service', 'level', 'msg', 'attrs'];

  /** The last records that loaded: a failed refresh shows its error above them. */
  private readonly records = linkedSignal<Polled<LogRecord[]> | undefined, LogRecord[]>({
    source: this.result,
    computation: (r, prev) => r?.data ?? prev?.value ?? [],
  });

  /** SERVICES plus any other service in the rows or picked now. */
  protected readonly services = computed(() =>
    [...new Set([...SERVICES, ...this.records().map((r) => r.service), this.service()])].filter(
      (s) => s !== '',
    ),
  );

  protected readonly rows = computed(() =>
    this.records().map((r: LogRecord): Row => ({
      key: `${r.time} ${r.service} ${r.msg} ${JSON.stringify(r.attrs)}`,
      time: formatLogTimeIST(r.time),
      service: r.service,
      level: r.level,
      tone: r.level === 'ERROR' ? 'bad' : r.level === 'WARN' ? 'warn' : '',
      msg: r.msg,
      attrs: formatAttrs(r.attrs),
      all: Object.entries(r.attrs).map(([key, v]) => ({ key, value: formatValue(v) })),
    })),
  );

  /** Keys of the rows showing all their attributes. */
  protected readonly opened = signal<ReadonlySet<string>>(new Set());

  protected toggle(key: string): void {
    this.opened.update((keys) => {
      const next = new Set(keys);
      if (!next.delete(key)) {
        next.add(key);
      }
      return next;
    });
  }

  protected rowClick(e: Event, key: string): void {
    if (isRowClick(e)) {
      this.toggle(key);
    }
  }

  /** Keeps a row's elements across refreshes, so focus and selected text survive. */
  protected readonly trackByKey = (_: number, r: Row): string => r.key;

  /** An input's value, for (input) handlers. */
  protected value(e: Event): string {
    return (e.target as HTMLInputElement).value;
  }
}

function formatValue(v: unknown): string {
  return typeof v === 'string' ? v : JSON.stringify(v);
}

/** {"component":"quotes","n":3} → "component=quotes n=3", without version. */
export function formatAttrs(attrs: Record<string, unknown>): string {
  return Object.entries(attrs)
    .filter(([key]) => key !== 'version')
    .map(([key, v]) => `${key}=${formatValue(v)}`)
    .join(' ');
}
