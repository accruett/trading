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

/** Talks to /api/v1/broker-accounts for the logged-in user. */
@Injectable({ providedIn: 'root' })
export class BrokerAccountsService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/broker-accounts';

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
}
