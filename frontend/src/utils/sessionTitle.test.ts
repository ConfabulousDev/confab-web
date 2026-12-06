import { describe, it, expect } from 'vitest';
import { getSessionTitle, getAutoSessionTitle } from './sessionTitle';

const ALL = {
  custom_title: 'Custom',
  suggested_session_title: 'Suggested',
  summary: 'Summary',
  first_user_message: 'First message',
};

describe('getSessionTitle', () => {
  it('prefers custom > suggested > summary > first user message', () => {
    expect(getSessionTitle(ALL)).toBe('Custom');
    expect(getSessionTitle({ ...ALL, custom_title: null })).toBe('Suggested');
    expect(getSessionTitle({ ...ALL, custom_title: null, suggested_session_title: null })).toBe('Summary');
    expect(getSessionTitle({ first_user_message: 'First message' })).toBe('First message');
  });

  it('skips an empty custom title and falls through to the suggested title', () => {
    expect(getSessionTitle({ ...ALL, custom_title: '' })).toBe('Suggested');
  });

  it('skips each empty field in turn', () => {
    expect(getSessionTitle({ ...ALL, custom_title: '', suggested_session_title: '' })).toBe('Summary');
    expect(
      getSessionTitle({ ...ALL, custom_title: '', suggested_session_title: '', summary: '' }),
    ).toBe('First message');
  });

  it('returns null when every field is empty or missing', () => {
    expect(getSessionTitle({})).toBeNull();
    expect(
      getSessionTitle({ custom_title: '', suggested_session_title: '', summary: '', first_user_message: '' }),
    ).toBeNull();
    expect(
      getSessionTitle({ custom_title: null, suggested_session_title: null, summary: null, first_user_message: null }),
    ).toBeNull();
  });
});

describe('getAutoSessionTitle', () => {
  it('ignores the custom title', () => {
    expect(getAutoSessionTitle(ALL)).toBe('Suggested');
  });

  it('skips an empty suggested title and summary', () => {
    expect(getAutoSessionTitle({ ...ALL, suggested_session_title: '' })).toBe('Summary');
    expect(getAutoSessionTitle({ ...ALL, suggested_session_title: '', summary: '' })).toBe('First message');
  });

  it('returns null when no auto-derived source is set', () => {
    expect(getAutoSessionTitle({ custom_title: 'Custom' })).toBeNull();
    expect(getAutoSessionTitle({ suggested_session_title: '', summary: '', first_user_message: '' })).toBeNull();
  });
});
