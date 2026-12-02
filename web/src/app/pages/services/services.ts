import { Component, computed, inject, signal } from '@angular/core';
import { MatSortModule, Sort } from '@angular/material/sort';
import { MatTableModule } from '@angular/material/table';

import { ServiceStatus, SystemService } from '../../core/system/system.service';
import { formatAge, formatDateTimeIST } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { poll } from '../../ui/poll';
import { sortRows } from '../../ui/sort';

/** /observability/services: every process's heartbeat and trader's build. */
@Component({
  selector: 'app-services',
  imports: [PageHeader, Loading, MatTableModule, MatSortModule],
  templateUrl: './services.html',
  styleUrl: './services.scss',
})
export class Services {
  private readonly system = inject(SystemService);

  protected readonly status = poll(() => this.system.status(), 15_000);
  protected readonly columns = [
    'service',
    'alive',
    'instance',
    'version',
    'started_at',
    'last_seen_at',
  ];
  protected readonly sort = signal<Sort>({ active: '', direction: '' });

  /** Services sorted by the header the user picked; ISO times sort as text. */
  protected readonly rows = computed(() =>
    sortRows(this.status()?.data?.services ?? [], this.sort(), (s, col) => {
      if (col === 'last_seen_at') {
        return -Date.parse(s.last_seen_at); // the column shows an age: ascending = most recent first
      }
      const v = s[col as keyof ServiceStatus];
      return typeof v === 'boolean' ? Number(v) : v;
    }),
  );

  protected readonly age = formatAge;
  protected readonly dateTime = formatDateTimeIST;
  protected readonly trackByService = (_: number, s: ServiceStatus): string =>
    `${s.service}/${s.instance}`;
}
