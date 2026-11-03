import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';

/** A saved broker account. The secret is never returned, only whether one is set. */
export interface BrokerAccount {
  broker: string;
  api_key: string;
  secret_set: boolean;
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
  /** stale: issued for an API key the account no longer has (Disconnect revokes it) */
  state: 'connected' | 'expired' | 'stale' | 'disconnected';
  account_id: string;
  account_name: string;
  /** null when disconnected */
  expires_at: string | null;
  /** false until the server can log in to this broker */
  login_available: boolean;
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

  sessions(): Observable<BrokerSessionList> {
    return this.http.get<BrokerSessionList>(this.sessionsBase);
  }

  disconnect(broker: string): Observable<void> {
    return this.http.delete<void>(`${this.sessionsBase}/${encodeURIComponent(broker)}`);
  }

  /** Where the browser goes to start the broker login (a full navigation, not XHR). */
  loginUrl(broker: string): string {
    return `${this.sessionsBase}/${encodeURIComponent(broker)}/login`;
  }
}
