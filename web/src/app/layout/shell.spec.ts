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

  /** Renders, then waits for the panel's @defer block to load. */
  async function settle(): Promise<void> {
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  }

  /** Presses a key on the page, as the user would anywhere. */
  async function press(key: string, mods: KeyboardEventInit = {}): Promise<KeyboardEvent> {
    const event = new KeyboardEvent('keydown', { key, cancelable: true, bubbles: true, ...mods });
    document.dispatchEvent(event);
    await settle();
    return event;
  }

  it('shows the button and no panel at first; the button opens the panel', async () => {
    expect(panel()).toBeNull();
    button()!.click();
    await settle();
    expect(panel()).not.toBeNull();
    expect(button()).toBeNull();
  });

  it('toggles the panel with Ctrl+K and ⌘K, keeping the browser away from its own Ctrl+K', async () => {
    const event = await press('k', { ctrlKey: true });
    expect(panel()).not.toBeNull();
    expect(event.defaultPrevented).toBe(true);
    await press('k', { metaKey: true });
    expect(panel()).toBeNull();
  });

  it('closes the panel on Esc and on its close button', async () => {
    await press('k', { ctrlKey: true });
    await press('Escape');
    expect(panel()).toBeNull();

    await press('k', { ctrlKey: true });
    (panel()!.querySelector('button.icon') as HTMLButtonElement).click();
    await settle();
    expect(panel()).toBeNull();
    expect(button()).not.toBeNull();
  });

  it('leaves the panel open on an Esc a Material select or autocomplete already handled', async () => {
    await press('k', { ctrlKey: true });
    const esc = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true, bubbles: true });
    esc.preventDefault();
    document.dispatchEvent(esc);
    await settle();
    expect(panel()).not.toBeNull();
  });
});
