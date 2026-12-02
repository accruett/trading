import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

/** An instrument in the universe, from GET /api/v1/market/universe. */
export interface UniverseInstrument {
  instrument_id: number;
  segment: string;
  tradingsymbol: string;
  name: string;
  instrument_type: string;
  added_at: string;
  /** False once the broker no longer lists it: marketd skips it; re-add the current row. */
  listed: boolean;
}

/** A search result, from GET /api/v1/market/instruments/search. */
export interface InstrumentMatch {
  instrument_id: number;
  segment: string;
  tradingsymbol: string;
  name: string;
  instrument_type: string;
  in_universe: boolean;
}

/**
 * Talks to /api/v1/market/universe: the cash and index instruments marketd
 * streams and syncs candles for, and strategies will choose from.
 */
@Injectable({ providedIn: 'root' })
export class InstrumentsService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/market/universe';

  universe(): Observable<UniverseInstrument[]> {
    return this.http
      .get<{ instruments: UniverseInstrument[] }>(this.base)
      .pipe(map((r) => r.instruments));
  }

  /** Cash and index instruments by symbol prefix or name; q needs 2+ characters. */
  search(q: string): Observable<InstrumentMatch[]> {
    return this.http
      .get<{ instruments: InstrumentMatch[] }>('/api/v1/market/instruments/search', {
        params: { q },
      })
      .pipe(map((r) => r.instruments));
  }

  add(id: number): Observable<void> {
    return this.http.put<void>(`${this.base}/${id}`, null);
  }

  remove(id: number): Observable<void> {
    return this.http.delete<void>(`${this.base}/${id}`);
  }
}
