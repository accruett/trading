import { Component, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute } from '@angular/router';
import { map } from 'rxjs';

import type { NavItem } from '../layout/nav';
import { PageHeader } from './page-header';

/** What every nav item without a page opens: its place in the app, and what it waits for. */
@Component({
  selector: 'app-planned',
  imports: [PageHeader],
  templateUrl: './planned.html',
  styleUrl: './planned.scss',
})
export class Planned {
  protected readonly route = toSignal(
    inject(ActivatedRoute).data.pipe(map((d) => d as { item: NavItem; group: string })),
  );
}
