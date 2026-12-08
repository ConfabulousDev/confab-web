import { useEffect, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import Modal from './Modal';
import Button from './Button';
import Alert from './Alert';
import styles from './ConfirmDialog.module.css';

/** A "type X to confirm" guard for destructive actions. */
interface RequireText {
  /** The text the user must type (also the input placeholder). */
  value: string;
  /** Label for the input. */
  label: ReactNode;
  /** Compare case-insensitively (input and value are always trimmed). */
  caseInsensitive?: boolean;
  inputMode?: 'text' | 'numeric';
}

interface ConfirmDialogProps {
  isOpen: boolean;
  title: string;
  /** Body: what will happen, and any warning. */
  children?: ReactNode;
  confirmLabel: string;
  confirmVariant?: 'danger' | 'primary';
  /** Receives the trimmed typed text when `requireText` is set, else ''. */
  onConfirm: (typedText: string) => void;
  onCancel: () => void;
  /** An action is in flight: both buttons are disabled and the dialog can't be dismissed. */
  busy?: boolean;
  /** Confirm-button label while busy (defaults to confirmLabel). */
  busyLabel?: string;
  /** Disable confirm for a caller-side reason (e.g. data still loading). */
  confirmDisabled?: boolean;
  /** Inline error shown above the body. */
  error?: ReactNode;
  requireText?: RequireText;
}

function normalize(text: string, caseInsensitive: boolean | undefined): string {
  const trimmed = text.trim();
  return caseInsensitive ? trimmed.toLowerCase() : trimmed;
}

/**
 * The app's one confirmation dialog: title, body, Cancel + confirm buttons,
 * built on Modal. Rendered into document.body so it stacks above (and isn't
 * nested in) another modal such as ShareDialog. Escape cancels.
 */
function ConfirmDialog({ isOpen, busy = false, onCancel, ...rest }: ConfirmDialogProps) {
  useEffect(() => {
    if (!isOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busy) onCancel();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [isOpen, busy, onCancel]);

  if (!isOpen) return null;

  const cancel = () => {
    if (!busy) onCancel();
  };

  return createPortal(
    <Modal isOpen onClose={cancel} ariaLabel={rest.title} className={styles.dialog}>
      {/* Mounted only while open, so the typed text resets on every open. */}
      <ConfirmDialogBody {...rest} busy={busy} onCancel={cancel} />
    </Modal>,
    document.body,
  );
}

function ConfirmDialogBody({
  title,
  children,
  confirmLabel,
  confirmVariant = 'danger',
  onConfirm,
  onCancel,
  busy,
  busyLabel,
  confirmDisabled = false,
  error,
  requireText,
}: Omit<ConfirmDialogProps, 'isOpen'> & { busy: boolean }) {
  const [typed, setTyped] = useState('');
  const textMatches =
    !requireText ||
    normalize(typed, requireText.caseInsensitive) === normalize(requireText.value, requireText.caseInsensitive);
  const canConfirm = !busy && !confirmDisabled && textMatches;

  const confirm = () => {
    if (canConfirm) onConfirm(typed.trim());
  };

  return (
    <div className={styles.body}>
      <h3 className={styles.title}>{title}</h3>
      {error && <Alert variant="error">{error}</Alert>}
      {children && <div className={styles.content}>{children}</div>}
      {requireText && (
        <label className={styles.requireText}>
          <span>{requireText.label}</span>
          <input
            type="text"
            inputMode={requireText.inputMode}
            className={styles.input}
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                confirm();
              }
            }}
            placeholder={requireText.value}
            autoComplete="off"
            autoFocus
          />
        </label>
      )}
      <div className={styles.actions}>
        <Button variant={confirmVariant} onClick={confirm} disabled={!canConfirm}>
          {busy && busyLabel ? busyLabel : confirmLabel}
        </Button>
        <Button variant="secondary" onClick={onCancel} disabled={busy}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

export default ConfirmDialog;
