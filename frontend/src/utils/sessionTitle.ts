// Display-title derivation for a session. Mirrors the backend's
// db.SessionTitleExpr: each source is skipped when null OR empty, so a stored
// '' never hides a later candidate. Call sites keep their own final fallback
// ("Session <id8>" in the header and tab title, "Untitled" in the list).

interface SessionTitleSources {
  custom_title?: string | null;
  suggested_session_title?: string | null;
  summary?: string | null;
  first_user_message?: string | null;
}

/** Auto-derived title (suggested > summary > first user message), ignoring any custom title. */
export function getAutoSessionTitle(session: SessionTitleSources): string | null {
  return session.suggested_session_title || session.summary || session.first_user_message || null;
}

/** Display title: custom title, else the auto-derived title. */
export function getSessionTitle(session: SessionTitleSources): string | null {
  return session.custom_title || getAutoSessionTitle(session);
}
