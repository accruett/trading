import { Component, computed, inject } from '@angular/core';
import { RouterLink } from '@angular/router';

import { SystemService, TickerStatus } from '../../core/system/system.service';
import { formatAge, formatCount, formatDateTimeIST, formatTimeIST } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { poll } from '../../ui/poll';
import { BrokerAccountsService } from '../broker-accounts/broker-accounts.service';

/** How often the overview refreshes; matches the heartbeat and ticker status interval. */
const REFRESH_MS = 15_000;

/** Processes that don't exist yet, shown as dashed tiles after the live ones. */
const PLANNED = [
  { name: 'engine', role: 'Strategies, orders, risk' },
  { name: 'guardian', role: 'Kill switch, emergency exits' },
];

/** Pill class and label for a ticker status. */
export function tickerPill(t: TickerStatus): { cls: string; label: string } {
  if (!t.alive) {
    return { cls: 'bad', label: 'marketd not reporting' };
  }
  switch (t.state) {
    case 'streaming':
      return { cls: 'ok', label: 'streaming' };
    case 'retrying':
      return { cls: 'warn', label: 'retrying' };
    default:
      return { cls: '', label: t.state };
  }
}

/** /: process health, the ticker and broker sessions at a glance. */
@Component({
  selector: 'app-overview',
  imports: [PageHeader, Loading, RouterLink],
  templateUrl: './overview.html',
  styleUrl: './overview.scss',
})
export class Overview {
  private readonly system = inject(SystemService);
  private readonly brokers = inject(BrokerAccountsService);

  protected readonly status = poll(() => this.system.status(), REFRESH_MS);
  protected readonly ticker = poll(() => this.system.ticker(), REFRESH_MS);
  protected readonly sessions = poll(() => this.brokers.sessions(), REFRESH_MS);
  protected readonly pill = computed(() => {
    const t = this.ticker()?.data;
    return t ? tickerPill(t) : { cls: '', label: '' };
  });
  protected readonly planned = PLANNED;

  protected readonly age = formatAge;
  protected readonly count = formatCount;
  protected readonly time = formatTimeIST;
  protected readonly dateTime = formatDateTimeIST;

  /** The domain colour of a process tile. */
  protected color(service: string): string {
    const domain: Record<string, string> = {
      marketd: '--d-market',
      trader: '--d-trader',
      engine: '--d-engine',
      guardian: '--d-guardian',
    };
    return `var(${domain[service] ?? '--d-infra'})`;
  }
}
