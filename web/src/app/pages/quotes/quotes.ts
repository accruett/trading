import { HttpClient } from '@angular/common/http';
import { Component, computed, inject, signal } from '@angular/core';
import { MatSortModule, Sort } from '@angular/material/sort';
import { MatTableModule } from '@angular/material/table';
import { map } from 'rxjs';

import { background } from '../../core/progress/progress';
import { formatAge, formatCount, formatPaise } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { poll } from '../../ui/poll';
import { sortRows } from '../../ui/sort';

/** One instrument's latest tick, from GET /api/v1/market/quotes. */
export interface Quote {
  instrument_id: number;
  /** Empty when trader has no instruments row for the id. */
  tradingsymbol: string;
  segment: string;
  ltp_paise: number;
  volume: number;
  oi: number;
  at: string;
}

/** Quotes are memory-only in trader and change every tick, so refresh often. */
const REFRESH_MS = 2_000;

/** A quote ready to show, with the raw values its columns sort by. */
interface Row {
  id: number;
  symbol: string;
  segment: string;
  ltp: string;
  volume: string;
  oi: string;
  age: string;
  sortBy: Record<string, string | number>;
}

/** /market/quotes: the latest tick of every subscribed instrument. */
@Component({
  selector: 'app-quotes',
  imports: [PageHeader, Loading, MatTableModule, MatSortModule],
  templateUrl: './quotes.html',
  styleUrl: './quotes.scss',
})
export class Quotes {
  private readonly http = inject(HttpClient);

  protected readonly quotes = poll(
    () =>
      this.http
        .get<{ quotes: Quote[] }>('/api/v1/market/quotes', { context: background() })
        .pipe(map((r) => r.quotes)),
    REFRESH_MS,
  );

  protected readonly columns = ['symbol', 'segment', 'ltp', 'volume', 'oi', 'age'];
  protected readonly sort = signal<Sort>({ active: '', direction: '' });

  /** Quotes formatted for display and sorted by the header the user picked; ages are as of the latest poll. */
  protected readonly rows = computed(() => {
    const now = Date.now();
    const rows = (this.quotes()?.data ?? []).map((q): Row => ({
      id: q.instrument_id,
      symbol: q.tradingsymbol || `#${q.instrument_id}`,
      segment: q.segment,
      ltp: formatPaise(q.ltp_paise),
      volume: q.volume ? formatCount(q.volume) : '—',
      oi: q.oi ? formatCount(q.oi) : '—',
      age: formatAge(q.at, now),
      sortBy: {
        symbol: q.tradingsymbol || `#${q.instrument_id}`,
        segment: q.segment,
        ltp: q.ltp_paise,
        volume: q.volume,
        oi: q.oi,
        age: now - Date.parse(q.at),
      },
    }));
    return sortRows(rows, this.sort(), (r, col) => r.sortBy[col] ?? '');
  });

  protected readonly trackById = (_: number, r: Row): number => r.id;
}
