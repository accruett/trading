import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';

import { background } from '../../core/progress/progress';

/** A saved broker account. The secret is never returned. */
export interface BrokerAccount {
  broker: string;
  api_key: string;
  /** The app's market-data account: marketd streams live ticks from it. One per app. */
  market_data: boolean;
  updated_at: string;
}

/** GET /api/v1/broker-accounts: the brokers the server supports and the user's saved accounts. */
export interface BrokerAccountList {
  supported: string[];
  accounts: BrokerAccount[];
}

/** A saved account's connection to its broker. The access token is never returned. */
export interface BrokerSession {
  broker: string;
  state: 'connected' | 'expired' | 'disconnected';
  account_id: string;
  account_name: string;
  /** null when disconnected */
  expires_at: string | null;
}

/** GET /api/v1/broker-sessions: one entry per saved account. */
export interface BrokerSessionList {
  sessions: BrokerSession[];
}

/** Talks to /api/v1/broker-accounts and /api/v1/broker-sessions for the logged-in user. */
@Injectable({ providedIn: 'root' })
export class BrokerAccountsService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/broker-accounts';
  private readonly sessionsBase = '/api/v1/broker-sessions';

  list(): Observable<BrokerAccountList> {
    return this.http.get<BrokerAccountList>(this.base);
  }

  save(broker: string, apiKey: string, apiSecret: string): Observable<void> {
    return this.http.put<void>(`${this.base}/${encodeURIComponent(broker)}`, {
      api_key: apiKey,
      api_secret: apiSecret,
    });
  }

  remove(broker: string): Observable<void> {
    return this.http.delete<void>(`${this.base}/${encodeURIComponent(broker)}`);
  }

  /** Makes the user's account for broker the app's market-data account, replacing any other. */
  useForMarketData(broker: string): Observable<void> {
    return this.http.put<void>(`${this.base}/${encodeURIComponent(broker)}/market-data`, null);
  }

  /** Polled by the overview, so a background() call: no progress bar. */
  sessions(): Observable<BrokerSessionList> {
    return this.http.get<BrokerSessionList>(this.sessionsBase, { context: background() });
  }

  disconnect(broker: string): Observable<void> {
    return this.http.delete<void>(`${this.sessionsBase}/${encodeURIComponent(broker)}`);
  }

  /** Where the browser goes to start the broker login (a full navigation, not XHR). */
  loginUrl(broker: string): string {
    return `${this.sessionsBase}/${encodeURIComponent(broker)}/login`;
  }

  /** The absolute URL the broker redirects back to; registered in the broker's developer app. */
  callbackUrl(broker: string): string {
    return `${window.location.origin}${this.sessionsBase}/${encodeURIComponent(broker)}/callback`;
  }
}
