import { HttpErrorResponse } from '@angular/common/http';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';

import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { apiError } from '../../ui/api-error';
import { BrokerCard } from './broker-card';
import { BrokerAccountList, BrokerAccountsService, BrokerSession } from './broker-accounts.service';

/** Messages for the ?session= result the server redirects back with after a broker login. */
const loginMessages: Record<string, { text: (broker: string) => string; error: boolean }> = {
  ok: { text: (b) => `Connected to ${b}.`, error: false },
  failed: { text: (b) => `Login to ${b} failed. Try again.`, error: true },
  no_credentials: { text: (b) => `Save your ${b} API credentials before logging in.`, error: true },
  unavailable: { text: (b) => `Login to ${b} isn't available yet.`, error: true },
};

/** /settings/brokers: one card per supported broker. */
@Component({
  selector: 'app-broker-accounts',
  imports: [BrokerCard, Loading, PageHeader],
  templateUrl: './broker-accounts.html',
  styleUrl: './broker-accounts.scss',
})
export class BrokerAccounts implements OnInit {
  private readonly svc = inject(BrokerAccountsService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);

  /** Loaded separately, so a failing sessions call doesn't hide the credentials. */
  private readonly accountList = signal<BrokerAccountList | undefined>(undefined);
  private readonly sessionList = signal<BrokerSession[]>([]);
  /** The raw ?session=&broker= the server redirected back with after a broker login. */
  private readonly loginResult = signal<{ result: string; broker: string | null } | undefined>(
    undefined,
  );

  protected readonly error = signal('');
  protected readonly sessionsError = signal('');

  protected readonly brokers = computed(() => {
    const list = this.accountList();
    if (!list) {
      return [];
    }
    const byBroker = new Map(list.accounts.map((a) => [a.broker, a]));
    const sessionOf = new Map(this.sessionList().map((s) => [s.broker, s]));
    return list.supported.map((broker) => ({
      broker,
      account: byBroker.get(broker),
      session: sessionOf.get(broker),
    }));
  });

  /**
   * The login result as a notice, once the supported brokers are known: ?broker= is
   * shown only if it names one of them, so a crafted link can't put its own text here.
   */
  protected readonly notice = computed(() => {
    const r = this.loginResult();
    const list = this.accountList();
    if (!r || !list) {
      return undefined;
    }
    const msg = loginMessages[r.result] ?? loginMessages['failed'];
    const name = r.broker && list.supported.includes(r.broker) ? r.broker : 'the broker';
    return { text: msg.text(name), error: msg.error };
  });

  ngOnInit(): void {
    this.takeLoginResult();
    this.load();
  }

  load(): void {
    this.svc.list().subscribe({
      next: (list) => {
        this.error.set('');
        this.accountList.set(list);
      },
      error: (err: HttpErrorResponse) => this.error.set(apiError(err, 'Failed to load accounts')),
    });
    this.svc.sessions().subscribe({
      next: ({ sessions }) => {
        this.sessionsError.set('');
        this.sessionList.set(sessions);
      },
      error: (err: HttpErrorResponse) => {
        this.sessionList.set([]);
        this.sessionsError.set(apiError(err, "Couldn't load connection status"));
      },
    });
  }

  /** Reads ?session=&broker= once, then drops them from the URL so a reload doesn't repeat it. */
  private takeLoginResult(): void {
    const params = this.route.snapshot.queryParamMap;
    const result = params.get('session');
    if (!result) {
      return;
    }
    this.loginResult.set({ result, broker: params.get('broker') });
    void this.router.navigate([], { relativeTo: this.route, queryParams: {}, replaceUrl: true });
  }
}
