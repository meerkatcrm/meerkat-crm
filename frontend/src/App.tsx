import { lazy, useState, useEffect, Suspense, useMemo, MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import LoginPage from './LoginPage';
import RegisterPage from './RegisterPage';
import { getToken, logoutAndRedirect, isAdmin, fetchAndCacheUserInfo } from './auth';
import { applyUserPreferences } from './utils/userPreferences';
import { BrowserRouter as Router, Routes, Route, Link, useLocation, useNavigate, Navigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  AppBar,
  Toolbar,
  IconButton,
  Typography,
  Drawer,
  List,
  ListItem,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Box,
  Button,
  CircularProgress,
  useTheme,
  useMediaQuery,
  Collapse,
  Tooltip,
  Menu,
  MenuItem,
  Snackbar,
  Alert
} from '@mui/material';
import HeaderSearch from './components/HeaderSearch';
import DefaultCountryPrompt from './components/DefaultCountryPrompt';
import MenuIcon from '@mui/icons-material/Menu';
import DashboardIcon from '@mui/icons-material/Dashboard';
import ContactsIcon from '@mui/icons-material/Contacts';
import EventNoteIcon from '@mui/icons-material/EventNote';
import NoteIcon from '@mui/icons-material/Note';
import HubIcon from '@mui/icons-material/Hub';
import SettingsIcon from '@mui/icons-material/Settings';
import LogoutIcon from '@mui/icons-material/Logout';
import ExpandLess from '@mui/icons-material/ExpandLess';
import ExpandMore from '@mui/icons-material/ExpandMore';
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft';
import ChevronRightIcon from '@mui/icons-material/ChevronRight';

const ContactsPage = lazy(() => import('./ContactsPage'));
const DuplicatesPage = lazy(() => import('./DuplicatesPage'));
const PhoneReviewPage = lazy(() => import('./PhoneReviewPage'));
const TrashPage = lazy(() => import('./TrashPage'));
const BackupsPage = lazy(() => import('./BackupsPage'));
const ContactDetailPage = lazy(() => import('./ContactDetailPage'));
const ActivitiesPage = lazy(() => import('./ActivitiesPage'));
const NotesPage = lazy(() => import('./NotesPage'));
const SearchPage = lazy(() => import('./SearchPage'));
const DashboardPage = lazy(() => import('./DashboardPage'));
const SettingsPage = lazy(() => import('./SettingsPage'));
const NetworkPage = lazy(() => import('./NetworkPage'));
const UsersPage = lazy(() => import('./UsersPage'));
const IntegrationsPage = lazy(() => import('./IntegrationsPage'));
const DeviceAuthPage = lazy(() => import('./DeviceAuthPage'));
const ImportExportPage = lazy(() => import('./ImportExportPage'));
const ContactSettingsPage = lazy(() => import('./ContactSettingsPage'));

// Each lazily loaded page gets its own boundary, so the shell stays up while the page's chunk loads.
function LazyPage({ children }: { children: ReactNode }) {
  return (
    <Suspense
      fallback={
        <Box sx={{ display: 'flex', justifyContent: 'center', mt: 4 }}>
          <CircularProgress />
        </Box>
      }
    >
      {children}
    </Suspense>
  );
}

const EXPANDED_DRAWER_WIDTH = 240;
const COLLAPSED_DRAWER_WIDTH = 64;
const SIDEBAR_COLLAPSED_STORAGE_KEY = 'sidebarCollapsed';
// A native app sends its user to this page to approve its sign-in. Opened while signed
// out, the page is kept in this session storage key, so both the password and the SSO
// login (which returns to "/") can come back to it.
const DEVICE_AUTH_PATH = '/device';
const RETURN_TO_STORAGE_KEY = 'returnTo';

// Scroll to top on route change
function ScrollToTop() {
  const { pathname } = useLocation();

  useEffect(() => {
    window.scrollTo(0, 0);
  }, [pathname]);

  return null;
}

// Inner component that can use useLocation (must be inside Router)
function AppContent({ token, setToken }: { token: string | null; setToken: (token: string | null) => void }) {
  const { t } = useTranslation();
  const theme = useTheme();
  const location = useLocation();
  const navigate = useNavigate();
  const isMobile = useMediaQuery(theme.breakpoints.down('md'));
  const isPhoneWidth = useMediaQuery(theme.breakpoints.down('sm'));
  const [mobileDrawerOpen, setMobileDrawerOpen] = useState(false);
  const [settingsMenuOpen, setSettingsMenuOpen] = useState(false);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(
    () => localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY) === 'true'
  );
  const [settingsFlyoutAnchor, setSettingsFlyoutAnchor] = useState<HTMLElement | null>(null);

  const drawerWidth = sidebarCollapsed ? COLLAPSED_DRAWER_WIDTH : EXPANDED_DRAWER_WIDTH;

  const handleDrawerToggle = () => {
    setMobileDrawerOpen(!mobileDrawerOpen);
  };

  const handleSidebarCollapseToggle = () => {
    setSidebarCollapsed((prev) => {
      const next = !prev;
      localStorage.setItem(SIDEBAR_COLLAPSED_STORAGE_KEY, String(next));
      return next;
    });
  };

  useEffect(() => {
    if (!token) {
      if (location.pathname === DEVICE_AUTH_PATH) {
        sessionStorage.setItem(RETURN_TO_STORAGE_KEY, location.pathname + location.search);
      }
      return;
    }
    const returnTo = sessionStorage.getItem(RETURN_TO_STORAGE_KEY);
    sessionStorage.removeItem(RETURN_TO_STORAGE_KEY);
    // Only ever this app's own approval page, never a stored URL taken on trust.
    if (returnTo?.startsWith(DEVICE_AUTH_PATH)) {
      navigate(returnTo, { replace: true });
    }
  }, [token, location.pathname, location.search, navigate]);

  const [logoutFailed, setLogoutFailed] = useState(false);
  const handleLogout = async () => {
    try {
      await logoutAndRedirect();
    } catch {
      // Still signed in: say so instead of showing the login page.
      setLogoutFailed(true);
    }
  };

  // eslint-disable-next-line react-hooks/exhaustive-deps -- token changes trigger admin status recalculation
  const userIsAdmin = useMemo(() => isAdmin(), [token]);

  const mainNavItems = useMemo(() => [
    { text: t('nav.dashboard'), icon: <DashboardIcon />, path: '/' },
    { text: t('nav.contacts'), icon: <ContactsIcon />, path: '/contacts' },
    { text: t('nav.activities'), icon: <EventNoteIcon />, path: '/activities' },
    { text: t('nav.notes'), icon: <NoteIcon />, path: '/notes' },
    { text: t('nav.network'), icon: <HubIcon />, path: '/network' },
  ], [t]);

  const settingsSubItems = useMemo(() => {
    // The line under the last personal area sets the admin pages apart.
    const items: { text: string; path: string; divider?: boolean }[] = [
      { text: t('nav.account'), path: '/settings' },
      { text: t('nav.contacts'), path: '/settings/contacts' },
      { text: t('nav.integrations'), path: '/settings/integrations' },
      { text: t('nav.importExport'), path: '/settings/import-export', divider: userIsAdmin },
    ];
    if (userIsAdmin) {
      items.push({ text: t('nav.users'), path: '/users' });
      items.push({ text: t('nav.backups'), path: '/backups' });
    }
    return items;
  }, [t, userIsAdmin]);

  const handleSettingsMenuToggle = (event: ReactMouseEvent<HTMLElement>, collapsed: boolean) => {
    if (collapsed) {
      setSettingsFlyoutAnchor(event.currentTarget);
    } else {
      setSettingsMenuOpen(!settingsMenuOpen);
    }
  };

  const handleSettingsFlyoutClose = () => {
    setSettingsFlyoutAnchor(null);
  };

  const isSettingsActive = location.pathname.startsWith('/settings') || location.pathname.startsWith('/users') || location.pathname.startsWith('/backups');

  // Check if current path matches the nav item (handle exact match for "/" and prefix match for others)
  const isActiveRoute = (path: string) => {
    if (path === '/') {
      return location.pathname === '/';
    }
    return location.pathname.startsWith(path);
  };

  const renderDrawerContent = (collapsed: boolean) => (
    <Box>
      <Toolbar />
      <List>
        {mainNavItems.map((item) => (
          <ListItem key={item.text} disablePadding>
            <Tooltip title={collapsed ? item.text : ''} placement="right">
              <ListItemButton
                component={Link}
                to={item.path}
                onClick={isMobile ? handleDrawerToggle : undefined}
                selected={isActiveRoute(item.path)}
                sx={{
                  justifyContent: collapsed ? 'center' : 'flex-start',
                  px: collapsed ? 2 : 2.5,
                  '&.Mui-selected': {
                    backgroundColor: 'action.selected',
                  },
                  '&.Mui-selected:hover': {
                    backgroundColor: 'action.selected',
                  },
                }}
              >
                <ListItemIcon sx={{ minWidth: collapsed ? 0 : 40, justifyContent: 'center' }}>{item.icon}</ListItemIcon>
                {!collapsed && <ListItemText primary={item.text} />}
              </ListItemButton>
            </Tooltip>
          </ListItem>
        ))}
        {/* Settings submenu */}
        <ListItem disablePadding>
          <Tooltip title={collapsed ? t('nav.settings') : ''} placement="right">
            <ListItemButton
              onClick={(event) => handleSettingsMenuToggle(event, collapsed)}
              selected={isSettingsActive && (collapsed || !settingsMenuOpen)}
              sx={{
                justifyContent: collapsed ? 'center' : 'flex-start',
                px: collapsed ? 2 : 2.5,
                '&.Mui-selected': {
                  backgroundColor: 'action.selected',
                },
                '&.Mui-selected:hover': {
                  backgroundColor: 'action.selected',
                },
              }}
            >
              <ListItemIcon sx={{ minWidth: collapsed ? 0 : 40, justifyContent: 'center' }}><SettingsIcon /></ListItemIcon>
              {!collapsed && <ListItemText primary={t('nav.settings')} />}
              {!collapsed && (settingsMenuOpen ? <ExpandLess /> : <ExpandMore />)}
            </ListItemButton>
          </Tooltip>
        </ListItem>
        {!collapsed && (
          <Collapse in={settingsMenuOpen} timeout="auto" unmountOnExit>
            <List component="div" disablePadding>
              {settingsSubItems.map((item) => (
                <ListItem key={item.text} disablePadding divider={item.divider}>
                  <ListItemButton
                    component={Link}
                    to={item.path}
                    onClick={isMobile ? handleDrawerToggle : undefined}
                    selected={item.path === '/settings' ? location.pathname === '/settings' : isActiveRoute(item.path)}
                    sx={{
                      pl: 7.5,
                      '&.Mui-selected': {
                        backgroundColor: 'action.selected',
                      },
                      '&.Mui-selected:hover': {
                        backgroundColor: 'action.selected',
                      },
                    }}
                  >
                    <ListItemText primary={item.text} />
                  </ListItemButton>
                </ListItem>
              ))}
            </List>
          </Collapse>
        )}
      </List>
      {collapsed && (
        <Menu
          anchorEl={settingsFlyoutAnchor}
          open={Boolean(settingsFlyoutAnchor)}
          onClose={handleSettingsFlyoutClose}
          anchorOrigin={{ vertical: 'top', horizontal: 'right' }}
          transformOrigin={{ vertical: 'top', horizontal: 'left' }}
        >
          {settingsSubItems.map((item) => (
            <MenuItem
              key={item.text}
              component={Link}
              to={item.path}
              onClick={handleSettingsFlyoutClose}
              divider={item.divider}
              selected={item.path === '/settings' ? location.pathname === '/settings' : isActiveRoute(item.path)}
            >
              <ListItemText primary={item.text} />
            </MenuItem>
          ))}
        </Menu>
      )}
    </Box>
  );

  if (!token) {
    return (
      <Box sx={{ p: 2, width: '100%' }}>
        <Routes>
          <Route path="/register" element={<RegisterPage />} />
          <Route path="*" element={<LoginPage setToken={setToken} />} />
        </Routes>
      </Box>
    );
  }

  return (
    <>
      <AppBar
        position="fixed"
        sx={{
          zIndex: (theme) => theme.zIndex.drawer + 1,
          width: { md: `calc(100% - ${drawerWidth}px)` },
          ml: { md: `${drawerWidth}px` },
          transition: (theme) => theme.transitions.create(['width', 'margin'], {
            easing: theme.transitions.easing.sharp,
            duration: theme.transitions.duration.enteringScreen,
          }),
        }}
      >
        <Toolbar>
          {isMobile && (
            <IconButton 
              edge="start" 
              color="inherit" 
              aria-label="menu" 
              onClick={handleDrawerToggle} 
              sx={{ mr: { xs: 1, sm: 2 } }}
            >
              <MenuIcon />
            </IconButton>
          )}
          <Typography 
            variant="h6" 
            noWrap
            component={Link} 
            to="/" 
            sx={{ 
              flexGrow: 1, 
              minWidth: 0,
              textDecoration: 'none', 
              color: 'inherit',
              '&:hover': { opacity: 0.8 }
            }}
          >
            {t('app.title')}
          </Typography>
          <HeaderSearch />
          {isPhoneWidth ? (
            <Tooltip title={t('app.logout')}>
              <IconButton color="inherit" edge="end" aria-label={t('app.logout')} onClick={handleLogout}>
                <LogoutIcon />
              </IconButton>
            </Tooltip>
          ) : (
            <Button color="inherit" startIcon={<LogoutIcon />} onClick={handleLogout}>
              {t('app.logout')}
            </Button>
          )}
        </Toolbar>
      </AppBar>

      {/* Mobile drawer */}
      <Drawer
        variant="temporary"
        open={mobileDrawerOpen}
        onClose={handleDrawerToggle}
        sx={{
          display: { xs: 'block', md: 'none' },
          '& .MuiDrawer-paper': { boxSizing: 'border-box', width: EXPANDED_DRAWER_WIDTH }
        }}
      >
        {renderDrawerContent(false)}
      </Drawer>

      {/* Desktop drawer */}
      <Drawer
        variant="permanent"
        sx={{
          display: { xs: 'none', md: 'block' },
          width: drawerWidth,
          flexShrink: 0,
          whiteSpace: 'nowrap',
          transition: (theme) => theme.transitions.create('width', {
            easing: theme.transitions.easing.sharp,
            duration: theme.transitions.duration.enteringScreen,
          }),
          '& .MuiDrawer-paper': {
            width: drawerWidth,
            boxSizing: 'border-box',
            overflowX: 'hidden',
            transition: (theme) => theme.transitions.create('width', {
              easing: theme.transitions.easing.sharp,
              duration: theme.transitions.duration.enteringScreen,
            }),
          }
        }}
      >
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
          <Box sx={{ flexGrow: 1, overflowY: 'auto', overflowX: 'hidden' }}>
            {renderDrawerContent(sidebarCollapsed)}
          </Box>
          <Box sx={{ display: 'flex', justifyContent: sidebarCollapsed ? 'center' : 'flex-end', p: 1 }}>
            <IconButton onClick={handleSidebarCollapseToggle} size="small" aria-label={sidebarCollapsed ? t('nav.expandSidebar') : t('nav.collapseSidebar')}>
              {sidebarCollapsed ? <ChevronRightIcon /> : <ChevronLeftIcon />}
            </IconButton>
          </Box>
        </Box>
      </Drawer>

      <Box
        component="main"
        sx={{
          flexGrow: 1,
          // A flex item won't shrink below its content by default, which would let
          // one wide table or canvas stretch the whole page past the viewport.
          minWidth: 0,
          p: 2,
          width: { md: `calc(100% - ${drawerWidth}px)` },
          mt: 7,
          transition: (theme) => theme.transitions.create('width', {
            easing: theme.transitions.easing.sharp,
            duration: theme.transitions.duration.enteringScreen,
          }),
        }}
      >
        <Routes>
          <Route path="/contacts" element={<LazyPage><ContactsPage /></LazyPage>} />
          <Route path="/contacts/duplicates" element={<LazyPage><DuplicatesPage /></LazyPage>} />
          <Route path="/contacts/phone-reviews" element={<LazyPage><PhoneReviewPage /></LazyPage>} />
          <Route path="/contacts/trash" element={<LazyPage><TrashPage /></LazyPage>} />
          <Route path="/contacts/:id" element={<LazyPage><ContactDetailPage /></LazyPage>} />
          <Route path="/notes" element={<LazyPage><NotesPage /></LazyPage>} />
          <Route path="/activities" element={<LazyPage><ActivitiesPage /></LazyPage>} />
          <Route path="/search" element={<LazyPage><SearchPage /></LazyPage>} />
          <Route path="/settings" element={<LazyPage><SettingsPage /></LazyPage>} />
          <Route path="/settings/contacts" element={<LazyPage><ContactSettingsPage /></LazyPage>} />
          <Route path="/settings/integrations" element={<LazyPage><IntegrationsPage /></LazyPage>} />
          <Route path="/settings/import-export" element={<LazyPage><ImportExportPage /></LazyPage>} />
          {/* Where these pages were before the settings were regrouped. Most cards of the old Data page are under Integrations. */}
          <Route path="/settings/data" element={<Navigate to="/settings/integrations" replace />} />
          <Route path="/api-tokens" element={<Navigate to="/settings/integrations" replace />} />
          <Route path="/network" element={<LazyPage><NetworkPage /></LazyPage>} />
          <Route path="/users" element={<LazyPage><UsersPage /></LazyPage>} />
          <Route path="/backups" element={<LazyPage><BackupsPage /></LazyPage>} />
          <Route path={DEVICE_AUTH_PATH} element={<LazyPage><DeviceAuthPage /></LazyPage>} />
          <Route path="/" element={<LazyPage><DashboardPage /></LazyPage>} />
          <Route path="/login" element={<Navigate to="/" replace />} />
          <Route path="/register" element={<Navigate to="/" replace />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </Box>
      {token && <DefaultCountryPrompt />}
      <Snackbar open={logoutFailed} autoHideDuration={8000} onClose={() => setLogoutFailed(false)}>
        <Alert severity="error" onClose={() => setLogoutFailed(false)}>{t('app.logoutFailed')}</Alert>
      </Snackbar>
    </>
  );
}

function App() {
  const [token, setToken] = useState(getToken());

  useEffect(() => {
    // Restore session after OIDC redirect: the server sets the auth cookie but
    // localStorage is empty, so we fetch user info once to populate it.
    if (!getToken()) {
      fetchAndCacheUserInfo().then(info => {
        if (info) {
          applyUserPreferences(info);
          setToken(getToken());
        }
      });
    }
  }, []);

  useEffect(() => {
    // Listen for storage changes (e.g., logout in another tab)
    const onStorage = (e: StorageEvent) => {
      if (e.key === 'user_info') {
        setToken(getToken());
      }
    };
    window.addEventListener('storage', onStorage);
    return () => window.removeEventListener('storage', onStorage);
  }, []);

  return (
    <Router>
      <ScrollToTop />
      <Box sx={{ display: 'flex' }}>
        <AppContent token={token} setToken={setToken} />
      </Box>
    </Router>
  );
}

export default App;
