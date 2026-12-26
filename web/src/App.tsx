import { useEffect, useRef, useState } from 'react';
import {
  Calendar,
  Film,
  FolderKanban,
  HardDrive,
  Home,
  LayoutGrid,
  MoreHorizontal,
  Search,
  Sparkles,
} from 'lucide-react';
import { AnchoredPopover } from './components/AnchoredPopover';
import { CommandPalette } from './components/CommandPalette';
import { RollWorkbench } from './components/RollWorkbench';
import { installGlobalKeyboardPolicy } from './core/keyboard';
import { MotionPresence, useSlidingIndicator } from './core/motion';
import { useKino } from './core/store';
import type { PageKind } from './types';
import { CollectionsView } from './views/CollectionsView';
import { DiaryView } from './views/DiaryView';
import { HighlightsView } from './views/HighlightsView';
import { HomeView } from './views/HomeView';
import { LibraryView } from './views/LibraryView';
import { OperationsView } from './views/OperationsView';
import { PersonHubView } from './views/PersonHubView';
import { PlayerView } from './views/PlayerView';
import { WorkDetailView } from './views/WorkDetailView';

const DESKTOP_NAV: { id: PageKind; label: string }[] = [
  { id: 'home', label: '放映厅' },
  { id: 'library', label: '片库' },
  { id: 'collections', label: '合集' },
  { id: 'diary', label: '时间线' },
  { id: 'highlights', label: '高光' },
  { id: 'ops', label: '导入与存储' },
];

export function App() {
  const {
    route,
    navigate,
    toast,
    setCommandOpen,
    works,
    trash,
  } = useKino();

  const [scrolled, setScrolled] = useState(false);
  const [nasPopoverOpen, setNasPopoverOpen] = useState(false);
  const [mobileMoreOpen, setMobileMoreOpen] = useState(false);

  const navPillRef = useRef<HTMLElement>(null);
  const nasBtnRef = useRef<HTMLButtonElement>(null);
  const mobileMoreRef = useRef<HTMLButtonElement>(null);

  const isPlayer = route.page === 'player';
  const hasImmersiveHero = route.page === 'home' || route.page === 'detail' || route.page === 'person';

  const activeDesktopNav: PageKind =
    route.page === 'collection'
      ? 'collections'
      : route.page === 'detail' || route.page === 'person'
        ? 'library'
        : route.page;

  useSlidingIndicator(navPillRef, isPlayer ? null : activeDesktopNav);

  useEffect(() => {
    return installGlobalKeyboardPolicy(() => setCommandOpen(true));
  }, [setCommandOpen]);

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 20);
    onScroll();
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => window.removeEventListener('scroll', onScroll);
  }, []);

  const mediaCount = works.filter((w) => w.hasMedia).length;
  const archiveCount = works.length - mediaCount;

  return (
    <div className="kino-shell">
      {/* Concept B: Floating Centered Pill Topbar (Hidden in Player) */}
      {!isPlayer && (
        <header className={`kino-topbar ${scrolled || !hasImmersiveHero ? 'is-scrolled' : ''}`}>
          <button
            type="button"
            className="kino-brand motion-press"
            onClick={() => navigate({ page: 'home' })}
            aria-label="Kino 放映厅首页"
          >
            <span className="kino-brand-word">KINO</span>
            <span className="kino-brand-dot" />
          </button>

          <nav ref={navPillRef} className="kino-nav-pill motion-tabs" aria-label="主导航">
            {DESKTOP_NAV.map((item) => (
              <button
                key={item.id}
                type="button"
                className={`kino-nav-btn ${activeDesktopNav === item.id ? 'is-active' : ''}`}
                onClick={() => navigate({ page: item.id })}
              >
                {item.label}
              </button>
            ))}
          </nav>

          <div className="kino-topbar-right">
            <button
              type="button"
              className="kino-search-trigger motion-press"
              onClick={() => setCommandOpen(true)}
              aria-label="全局检索"
            >
              <Search size={14} />
              <span className="kino-search-label">搜片名、影人、台词…</span>
              <span className="kino-kbd">/</span>
            </button>

            <button
              ref={nasBtnRef}
              type="button"
              className="kino-nas-trigger motion-press"
              onClick={() => setNasPopoverOpen((o) => !o)}
              aria-label="nas 运行遥测"
            >
              <span className="kino-status-dot" />
              <span className="kino-nas-text k-nums">nas · 1.21 TB</span>
            </button>
          </div>
        </header>
      )}

      {/* Main Content Stage */}
      <main className={`kino-main ${!isPlayer && !hasImmersiveHero ? 'has-topbar-pad' : ''}`}>
        {route.page === 'home' && <HomeView />}
        {route.page === 'library' && <LibraryView />}
        {route.page === 'collections' && <CollectionsView key="collections-root" />}
        {route.page === 'collection' && <CollectionsView key={route.id ?? 'col'} activeCollectionId={route.id} />}
        {route.page === 'person' && <PersonHubView key={route.id ?? 'person'} personId={route.id} />}
        {route.page === 'detail' && <WorkDetailView key={route.id ?? 'detail'} workId={route.id} />}
        {route.page === 'player' && <PlayerView key={route.id ?? 'player'} workId={route.id} startSec={route.startSec} />}
        {route.page === 'diary' && <DiaryView />}
        {route.page === 'highlights' && <HighlightsView />}
        {route.page === 'ops' && <OperationsView />}
      </main>

      {/* Mobile Native 4-Tab Bottom Navigation Bar */}
      {!isPlayer && (
        <nav className="kino-mobile-tabbar" aria-label="移动端主导航">
          <button
            type="button"
            className={`kino-mobile-tab ${route.page === 'home' ? 'is-active' : ''}`}
            onClick={() => navigate({ page: 'home' })}
          >
            <Home size={20} strokeWidth={1.8} />
            <span>放映厅</span>
          </button>
          <button
            type="button"
            className={`kino-mobile-tab ${route.page === 'library' || route.page === 'detail' || route.page === 'person' ? 'is-active' : ''}`}
            onClick={() => navigate({ page: 'library' })}
          >
            <LayoutGrid size={20} strokeWidth={1.8} />
            <span>片库</span>
          </button>
          <button
            type="button"
            className={`kino-mobile-tab ${route.page === 'highlights' ? 'is-active' : ''}`}
            onClick={() => navigate({ page: 'highlights' })}
          >
            <Sparkles size={20} strokeWidth={1.8} />
            <span>高光</span>
          </button>
          <button
            ref={mobileMoreRef}
            type="button"
            className={`kino-mobile-tab ${route.page === 'collections' || route.page === 'collection' || route.page === 'diary' || route.page === 'ops' ? 'is-active' : ''}`}
            onClick={() => setMobileMoreOpen(true)}
          >
            <MoreHorizontal size={20} strokeWidth={1.8} />
            <span>更多</span>
          </button>
        </nav>
      )}

      {/* L2 Anchored Popover: nas Live Telemetry */}
      <AnchoredPopover
        open={nasPopoverOpen}
        onClose={() => setNasPopoverOpen(false)}
        anchorRef={nasBtnRef}
        align="right"
        width={280}
        sheetTitle="nas 运行状态"
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10, fontSize: 12.5 }}>
          <div style={{ fontWeight: 600, paddingBottom: 8, borderBottom: '1px solid var(--k-hairline)' }}>
            nas 本地主机遥测
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between' }}>
            <span style={{ color: 'var(--k-text-3)' }}>当前访问入口</span>
            <span className="k-mono" style={{ color: 'var(--k-success)' }}>nas LAN · 443</span>
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between' }}>
            <span style={{ color: 'var(--k-text-3)' }}>馆藏构成</span>
            <span className="k-nums">{mediaCount} 有片源 · {archiveCount} 仅档案</span>
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between' }}>
            <span style={{ color: 'var(--k-text-3)' }}>RTX 3070 槽位</span>
            <span className="k-mono">实时 0/2 · 后台 1/1</span>
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between' }}>
            <span style={{ color: 'var(--k-text-3)' }}>回收站待清理</span>
            <span className="k-nums" style={{ color: 'var(--k-gold)' }}>{trash.length} 项</span>
          </div>
          <button
            type="button"
            className="k-menu-item"
            style={{ marginTop: 4, background: 'var(--k-surface-2)', justifyContent: 'center', fontWeight: 500 }}
            onClick={() => {
              setNasPopoverOpen(false);
              navigate({ page: 'ops' });
            }}
          >
            打开导入与存储中心 →
          </button>
        </div>
      </AnchoredPopover>

      {/* Mobile "更多" Native Bottom Sheet */}
      <AnchoredPopover
        open={mobileMoreOpen}
        onClose={() => setMobileMoreOpen(false)}
        anchorRef={mobileMoreRef}
        sheetTitle="更多视图"
      >
        <div className="k-menu-list">
          <button
            type="button"
            className="k-menu-item"
            onClick={() => {
              setMobileMoreOpen(false);
              navigate({ page: 'collections' });
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
              <FolderKanban size={16} color="var(--k-accent)" /> 合集与主题片单
            </span>
          </button>
          <button
            type="button"
            className="k-menu-item"
            onClick={() => {
              setMobileMoreOpen(false);
              navigate({ page: 'diary' });
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
              <Calendar size={16} color="var(--k-gold)" /> 观影时间线与年度回顾
            </span>
          </button>
          <button
            type="button"
            className="k-menu-item"
            onClick={() => {
              setMobileMoreOpen(false);
              navigate({ page: 'ops' });
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
              <HardDrive size={16} color="var(--k-success)" /> 直接导入、存储与回收站
            </span>
          </button>
          <button
            type="button"
            className="k-menu-item"
            onClick={() => {
              setMobileMoreOpen(false);
              navigate({ page: 'person', id: 'p_dv' });
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
              <Film size={16} color="var(--k-text-2)" /> 影人聚合页示例（维伦纽瓦）
            </span>
          </button>
        </div>
      </AnchoredPopover>

      {/* L4 Global Workbenches */}
      <CommandPalette />
      <RollWorkbench />

      {/* Persistent Floating Toast with Inline Undo */}
      <MotionPresence present={Boolean(toast)} variant="dock" exitMs={150} className="k-toast-wrap">
        {toast && (
          <div className="k-toast" role="status">
            <span className="k-truncate">{toast.text}</span>
            {toast.undoLabel && toast.onUndo && (
              <button
                type="button"
                style={{ color: 'var(--k-gold)', fontWeight: 600, textDecoration: 'underline', flexShrink: 0 }}
                onClick={toast.onUndo}
              >
                {toast.undoLabel}
              </button>
            )}
          </div>
        )}
      </MotionPresence>
    </div>
  );
}
