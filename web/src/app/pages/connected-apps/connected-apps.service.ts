import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';

/** An app (Claude) that can read this user's data over MCP. */
export interface ConnectedApp {
  client_id: string;
  name: string;
  connected_at: string;
}

/** Talks to /api/v1/oauth/connections for the logged-in user. */
@Injectable({ providedIn: 'root' })
export class ConnectedAppsService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/oauth/connections';

  /** 404 when the server has no PUBLIC_URL: OAuth and MCP are off. */
  list(): Observable<ConnectedApp[]> {
    return this.http.get<ConnectedApp[]>(this.base);
  }

  disconnect(clientId: string): Observable<void> {
    return this.http.delete<void>(`${this.base}/${encodeURIComponent(clientId)}`);
  }
}
