import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';

import { Shell } from './shell';

describe('Shell: the Assistant', () => {
  let fixture: ComponentFixture<Shell>;
  let el: HTMLElement;

  beforeEach(async () => {
    TestBed.configureTestingModule({
      imports: [Shell],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    fixture = TestBed.createComponent(Shell);
    el = fixture.nativeElement as HTMLElement;
    await fixture.whenStable();
  });

  const panel = () => el.querySelector('app-assistant-panel');
  const button = () => el.querySelector('button.ask') as HTMLButtonElement | null;

  /** Presses a key on the page, as the user would anywhere. */
  function press(key: string, mods: KeyboardEventInit = {}): KeyboardEvent {
    const event = new KeyboardEvent('keydown', { key, cancelable: true, bubbles: true, ...mods });
    document.dispatchEvent(event);
    fixture.detectChanges();
    return event;
  }

  it('shows the button and no panel at first; the button opens the panel', () => {
    expect(panel()).toBeNull();
    button()!.click();
    fixture.detectChanges();
    expect(panel()).not.toBeNull();
    expect(button()).toBeNull();
  });

  it('toggles the panel with Ctrl+K and ⌘K, keeping the browser away from its own Ctrl+K', () => {
    const event = press('k', { ctrlKey: true });
    expect(panel()).not.toBeNull();
    expect(event.defaultPrevented).toBe(true);
    press('k', { metaKey: true });
    expect(panel()).toBeNull();
  });

  it('closes the panel on Esc and on its close button', () => {
    press('k', { ctrlKey: true });
    press('Escape');
    expect(panel()).toBeNull();

    press('k', { ctrlKey: true });
    (panel()!.querySelector('button.icon') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(panel()).toBeNull();
    expect(button()).not.toBeNull();
  });

  it('leaves the panel open on an Esc a Material select or autocomplete already handled', () => {
    press('k', { ctrlKey: true });
    const esc = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true, bubbles: true });
    esc.preventDefault();
    document.dispatchEvent(esc);
    fixture.detectChanges();
    expect(panel()).not.toBeNull();
  });
});
