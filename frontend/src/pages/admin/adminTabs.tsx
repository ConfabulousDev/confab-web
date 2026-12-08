import { lazy, type ComponentType, type LazyExoticComponent, type ReactNode } from 'react';
import type { AppConfig } from '@/contexts/AppConfigContext';
import {
  UsersIcon,
  AdminSharesIcon,
  AdminSmartRecapIcon,
  AdminCardsIcon,
  AdminUnpricedIcon,
  AdminPrecomputeFailuresIcon,
  AdminInsightsIcon,
} from '@/components/icons';

interface AdminTab {
  /** URL segment under /admin/. */
  path: string;
  label: string;
  icon: ReactNode;
  Component: LazyExoticComponent<ComponentType>;
  /** Feature gate: when it returns false the tab has no sidebar item and no route. */
  enabled?: (config: AppConfig) => boolean;
}

/** Every admin tab, in sidebar order. AdminPage builds both the sidebar and the routes from this list. */
export const ADMIN_TABS: AdminTab[] = [
  { path: 'users', label: 'Users', icon: UsersIcon, Component: lazy(() => import('./AdminUsersPage')) },
  {
    path: 'system-shares',
    label: 'System Shares',
    icon: AdminSharesIcon,
    Component: lazy(() => import('./AdminSystemSharesPage')),
    enabled: (c) => c.sharesEnabled,
  },
  {
    path: 'smart-recap',
    label: 'Smart Recap',
    icon: AdminSmartRecapIcon,
    Component: lazy(() => import('./AdminSmartRecapPage')),
    enabled: (c) => c.smartRecapEnabled,
  },
  {
    path: 'cards',
    label: 'Card Invalidations',
    icon: AdminCardsIcon,
    Component: lazy(() => import('./AdminCardInvalidationsPage')),
  },
  {
    path: 'unpriced-models',
    label: 'Unpriced Models',
    icon: AdminUnpricedIcon,
    Component: lazy(() => import('./AdminUnpricedModelsPage')),
  },
  {
    path: 'precompute-failures',
    label: 'Precompute Failures',
    icon: AdminPrecomputeFailuresIcon,
    Component: lazy(() => import('./AdminPrecomputeFailuresPage')),
  },
  {
    path: 'session-insights',
    label: 'Session Insights',
    icon: AdminInsightsIcon,
    Component: lazy(() => import('./AdminSessionInsightsPage')),
  },
];
