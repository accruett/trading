import { HttpClient, HttpParams } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { Params } from '@angular/router';
import { Observable } from 'rxjs';

/** Talks to /api/v1/oauth/consent. The query /connect got is passed on as it is. */
@Injectable({ providedIn: 'root' })
export class ConnectService {
  private readonly http = inject(HttpClient);
  private readonly url = '/api/v1/oauth/consent';

  /** Which app asks; 400 with the reason when the request is refused. */
  check(query: Params): Observable<{ client_name: string }> {
    return this.http.get<{ client_name: string }>(this.url, {
      params: new HttpParams({ fromObject: query }),
    });
  }

  /** Issues a one-time code; returns the client's redirect URL carrying it. */
  approve(query: Params): Observable<{ redirect: string }> {
    return this.http.post<{ redirect: string }>(this.url, null, {
      params: new HttpParams({ fromObject: query }),
    });
  }
}
