// The console's confirm dialog: its roles, its buttons and its default focus.
// The keys (Escape, Tab) are in e2e/users.spec.ts, in a real browser.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { askInApp, ConfirmDialog, ConfirmHost } from '../src/confirm.tsx';
import { t } from '../src/i18n.ts';

const noop = () => undefined;

describe('the confirm dialog', () => {
  test('an alertdialog named by its title and described by the question', () => {
    const html = renderToStaticMarkup(<ConfirmDialog text="Lock ana?" onAnswer={noop} />);
    expect(html).toContain('role="alertdialog"');
    expect(html).toContain('aria-modal="true"');
    expect(html).toContain(`<h2 id="confirm-title">${t('confirmTitle')}</h2>`);
    expect(html).toContain('<p id="confirm-text">Lock ana?</p>');
  });

  test('Cancel has the focus at first; the confirm button says what it does', () => {
    const html = renderToStaticMarkup(<ConfirmDialog text="Go?" onAnswer={noop} />);
    expect(html.match(/autofocus/gi)).toHaveLength(1);
    expect(html).toMatch(new RegExp(`<button[^>]*autofocus[^>]*>${t('cancel')}</button>`, 'i'));
    expect(html).toMatch(new RegExp(`<button[^>]*class="primary"[^>]*>${t('confirmGo')}</button>`));
  });

  test('a destructive action has a red button', () => {
    const html = renderToStaticMarkup(<ConfirmDialog text="Revoke?" confirm="Revoke" danger onAnswer={noop} />);
    expect(html).toMatch(/<button[^>]*class="danger"[^>]*>Revoke<\/button>/);
    expect(html).not.toContain('class="primary"');
  });

  test('nothing shows until something asks; without a host the answer is no', async () => {
    expect(renderToStaticMarkup(<ConfirmHost />)).toBe('');
    expect(await askInApp('Go?')).toBe(false);
  });
});
