// The console's own confirm dialog, in place of window.confirm. A screen asks
// through its `ask` prop; askInApp, the default, opens the dialog that
// ConfirmHost renders. A test passes a plain function instead.
import { useEffect, useRef, useState } from 'react';
import { t } from './i18n.ts';

export interface AskOpts {
  /** The confirm button's words; "Continue" when left out. */
  confirm?: string;
  /** It deletes, removes, revokes or locks: the confirm button is red. */
  danger?: boolean;
}

export type Ask = (text: string, opts?: AskOpts) => boolean | Promise<boolean>;

interface Question extends AskOpts {
  text: string;
  /** What had the focus, to give it back. */
  from: HTMLElement | null;
  answer: (yes: boolean) => void;
}

let show: ((q: Question) => void) | null = null;

/** Asks in the app's dialog; without a ConfirmHost on the page the answer is no. */
export const askInApp: Ask = (text, opts) =>
  new Promise<boolean>((resolve) => {
    if (!show) {
      resolve(false);
      return;
    }
    const from = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    show({ ...opts, text, from, answer: resolve });
  });

/** The dialog: Cancel has the focus at first, Tab stays on the two buttons,
 *  and Escape or a click on the backdrop cancels. */
export function ConfirmDialog({ text, confirm, danger = false, onAnswer }: AskOpts & { text: string; onAnswer: (yes: boolean) => void }) {
  const cancel = useRef<HTMLButtonElement>(null);
  const accept = useRef<HTMLButtonElement>(null);
  const answer = useRef(onAnswer);
  answer.current = onAnswer;
  useEffect(() => {
    // In the capture phase, so Escape doesn't also close a Modal underneath.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' && e.key !== 'Tab') return;
      e.preventDefault();
      e.stopPropagation();
      if (e.key === 'Escape') answer.current(false);
      else (document.activeElement === cancel.current ? accept : cancel).current?.focus();
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, []);
  return (
    <div
      className="modal-backdrop confirm-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onAnswer(false);
      }}
    >
      <div className="modal confirm" role="alertdialog" aria-modal="true" aria-labelledby="confirm-title" aria-describedby="confirm-text">
        <h2 id="confirm-title">{t('confirmTitle')}</h2>
        <p id="confirm-text">{text}</p>
        <div className="actions">
          <button ref={cancel} type="button" autoFocus onClick={() => onAnswer(false)}>{t('cancel')}</button>
          <button ref={accept} type="button" className={danger ? 'danger' : 'primary'} onClick={() => onAnswer(true)}>{confirm ?? t('confirmGo')}</button>
        </div>
      </div>
    </div>
  );
}

/** Renders the question askInApp was given; once per page. */
export function ConfirmHost() {
  const [question, setQuestion] = useState<Question | null>(null);
  const open = useRef<Question | null>(null);
  useEffect(() => {
    show = (q) => {
      open.current?.answer(false);
      open.current = q;
      setQuestion(q);
    };
    return () => {
      show = null;
      open.current?.answer(false);
      open.current = null;
    };
  }, []);
  if (!question) return null;
  const done = (yes: boolean) => {
    open.current = null;
    setQuestion(null);
    question.answer(yes);
    // After the asker has rendered: its button may be disabled until then.
    window.setTimeout(() => {
      if (document.activeElement === document.body && question.from?.isConnected) question.from.focus();
    }, 0);
  };
  return <ConfirmDialog key={question.text} text={question.text} confirm={question.confirm} danger={question.danger} onAnswer={done} />;
}
