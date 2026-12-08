import { Suspense } from 'react';
import { Routes, Route, Navigate, useMatch, useNavigate } from 'react-router-dom';
import { useDocumentTitle } from '@/hooks';
import { useAppConfig } from '@/hooks/useAppConfig';
import PageHeader from '@/components/PageHeader';
import PageSidebar, { SidebarItem } from '@/components/PageSidebar';
import { ADMIN_TABS } from './adminTabs';
import styles from './AdminPage.module.css';

const DEFAULT_TAB = '/admin/users';

function AdminPage() {
  useDocumentTitle('Admin');
  const navigate = useNavigate();
  const config = useAppConfig();
  const currentTab = useMatch('/admin/:tab/*')?.params.tab;
  const tabs = ADMIN_TABS.filter((t) => !t.enabled || t.enabled(config));

  return (
    <div className={styles.pageWrapper}>
      <PageSidebar title="Admin" collapsible={false}>
        {tabs.map((t) => (
          <SidebarItem
            key={t.path}
            icon={t.icon}
            label={t.label}
            active={currentTab === t.path}
            onClick={() => navigate(`/admin/${t.path}`)}
            collapsed={false}
          />
        ))}
      </PageSidebar>

      <div className={styles.mainContent}>
        <PageHeader title="Admin" />

        <div className={styles.container}>
          {/* Wait for the config: before it loads every feature flag is false,
              so a hard load of a gated tab would bounce to Users. */}
          {config.loaded && (
            <Suspense fallback={null}>
              <Routes>
                {tabs.map(({ path, Component }) => (
                  <Route key={path} path={path} element={<Component />} />
                ))}
                {/* /admin, unknown tabs and disabled tabs land on Users. */}
                <Route path="*" element={<Navigate to={DEFAULT_TAB} replace />} />
              </Routes>
            </Suspense>
          )}
        </div>
      </div>
    </div>
  );
}

export default AdminPage;
