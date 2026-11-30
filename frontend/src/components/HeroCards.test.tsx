import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import HeroCards from './HeroCards';

const ALL_TITLES = [
  'Analytics',
  'Org cost metrics',
  'Smart Recap',
  'Review',
  'Multi-provider support',
  'Retro',
  'PR Linking',
  'Share',
  'Self-Hosted',
  'How it works',
] as const;

function linkPosition(ariaLabel: string): number {
  const all = screen.getAllByRole('link');
  const i = all.findIndex((el) => el.getAttribute('aria-label') === ariaLabel);
  if (i < 0) throw new Error(`No link with aria-label "${ariaLabel}"`);
  return i;
}

describe('HeroCards', () => {
  it('renders all 10 cards as h3 headings', () => {
    render(<HeroCards />);
    for (const title of ALL_TITLES) {
      expect(screen.getByRole('heading', { name: title, level: 3 })).toBeInTheDocument();
    }
  });

  it('opens every link in a new tab with safe rel attrs', () => {
    render(<HeroCards />);
    const links = screen.getAllByRole('link');
    expect(links.length).toBeGreaterThan(0);
    for (const link of links) {
      expect(link).toHaveAttribute('target', '_blank');
      const rel = link.getAttribute('rel') ?? '';
      expect(rel).toContain('noopener');
      expect(rel).toContain('noreferrer');
    }
  });

  it('every card except Multi-provider has a Docs link with {title}: Docs aria-label', () => {
    render(<HeroCards />);
    for (const title of ALL_TITLES) {
      if (title === 'Multi-provider support') continue;
      expect(screen.getByRole('link', { name: `${title}: Docs` })).toBeInTheDocument();
    }
  });

  it('renders no Demo links (the public demo site is retired)', () => {
    render(<HeroCards />);
    expect(screen.queryAllByRole('link', { name: /: Demo$/ })).toHaveLength(0);
    expect(screen.queryAllByText(/^Demo/)).toHaveLength(0);
  });

  it('Multi-provider card renders Claude Code, Codex, OpenCode, Cursor docs in that order', () => {
    render(<HeroCards />);
    const claudeCode = linkPosition('Multi-provider support: Claude Code docs');
    const codex = linkPosition('Multi-provider support: Codex docs');
    const openCode = linkPosition('Multi-provider support: OpenCode docs');
    const cursor = linkPosition('Multi-provider support: Cursor docs');
    expect(claudeCode).toBeLessThan(codex);
    expect(codex).toBeLessThan(openCode);
    expect(openCode).toBeLessThan(cursor);
  });

  it('cards are not themselves buttons (no card-level role=button)', () => {
    render(<HeroCards />);
    expect(screen.queryAllByRole('button')).toHaveLength(0);
  });
});
