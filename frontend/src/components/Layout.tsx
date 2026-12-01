import { Outlet } from 'react-router-dom';
import { Sidebar } from './shell/Sidebar';
import { TopBar } from './shell/TopBar';

/**
 * The application shell: a sidebar, a top bar naming the current page, and the
 * page itself.
 *
 * The shell does not scroll: the document does, and the sidebar and top bar
 * are sticky. What that asks of a page is in adr/frontend-shell/scrolling.md.
 *
 * A page that holds a region which should fill the rest of the viewport and
 * scroll on its own, such as a deploy's log, marks its root with
 * `data-fill-viewport`. At desktop widths the shell is then exactly one
 * viewport tall, and the page gets a definite height through `flex-1` and
 * `min-h-0` without knowing how tall the chrome above it is.
 *
 * The shell is desktop-only by design. Below 1280px the layout still works,
 * but nothing collapses; the admin UI has no narrow variant yet.
 */
export default function Layout() {
  return (
    <div className="flex min-h-screen min-w-[1024px] bg-canvas xl:has-[[data-fill-viewport]]:h-screen">
      <Sidebar />
      <div className="flex min-w-0 flex-1 flex-col">
        <TopBar />
        <main className="flex min-h-0 flex-1 flex-col">
          <div className="flex min-h-0 flex-1 flex-col px-6 py-6">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  );
}
