import { Component, input } from '@angular/core';

/**
 * The bar at the top of every page: the nav group as an eyebrow, the page title,
 * then whatever the page projects on the right (status pills, actions).
 */
@Component({
  selector: 'app-page-header',
  templateUrl: './page-header.html',
  styleUrl: './page-header.scss',
})
export class PageHeader {
  readonly group = input.required<string>();
  readonly title = input.required<string>();
}
