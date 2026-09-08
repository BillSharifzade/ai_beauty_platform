/**
 * The moment before a shell knows who is looking at it.
 *
 * Plain page background and three dots, nothing else. It used to borrow the
 * sign-in page's layout, and once that page got the storefront photograph
 * behind its card, every route change flashed the photograph for a fraction
 * of a second. A loading state must look like the page it precedes.
 */
export function PageLoading() {
  return (
    <div className="page-loading" role="status" aria-label="Загрузка">
      <div className="typing" aria-hidden="true">
        <span />
        <span />
        <span />
      </div>
    </div>
  );
}
