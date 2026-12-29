import { useEffect, useMemo, useState } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import Select from './Select'

export const DEFAULT_PAGE_SIZE_OPTIONS = [10, 25, 50, 100] as const

const STORAGE_PREFIX = 'blockerd:pageSize:'

export function usePageSize(
  storageKey: string,
  defaultSize = 25,
  options: readonly number[] = DEFAULT_PAGE_SIZE_OPTIONS,
): [number, (next: number) => void] {
  const [pageSize, setPageSizeState] = useState<number>(() => {
    try {
      const raw = localStorage.getItem(STORAGE_PREFIX + storageKey)
      const parsed = raw ? Number.parseInt(raw, 10) : NaN
      if (Number.isFinite(parsed) && options.includes(parsed)) {
        return parsed
      }
    } catch {
      // ignore storage errors in restricted contexts
    }
    return defaultSize
  })

  const setPageSize = (next: number) => {
    const valid = options.includes(next) ? next : defaultSize
    setPageSizeState(valid)
    try {
      localStorage.setItem(STORAGE_PREFIX + storageKey, String(valid))
    } catch {
      // ignore
    }
  }

  return [pageSize, setPageSize]
}

export function useClientPagination<T>(
  items: readonly T[],
  storageKey: string,
  defaultSize = 10,
  options: readonly number[] = DEFAULT_PAGE_SIZE_OPTIONS,
) {
  const [pageSize, setPageSizeRaw] = usePageSize(storageKey, defaultSize, options)
  const [page, setPage] = useState(1)

  const total = items.length
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(page, totalPages)

  useEffect(() => {
    if (page !== safePage) {
      setPage(safePage)
    }
  }, [page, safePage])

  const pageItems = useMemo(() => {
    const start = (safePage - 1) * pageSize
    return items.slice(start, start + pageSize)
  }, [items, safePage, pageSize])

  const setPageSize = (next: number) => {
    setPageSizeRaw(next)
    setPage(1)
  }

  const resetPage = () => setPage(1)

  return {
    page: safePage,
    setPage,
    pageSize,
    setPageSize,
    pageItems,
    total,
    totalPages,
    resetPage,
  }
}

export interface PaginationProps {
  page: number
  pageSize: number
  total: number
  /** Count of rows actually returned for the current page (used for capped server feeds). */
  itemCount?: number
  /** True when `total` is a capped lower bound (e.g. 10,000+ rows on Query Log). */
  capped?: boolean
  pageSizeOptions?: readonly number[]
  onPageChange: (page: number) => void
  onPageSizeChange: (size: number) => void
}

type PageToken = number | 'ellipsis-prev' | 'ellipsis-next'

function buildPageTokens(page: number, totalPages: number): PageToken[] {
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, i) => i + 1)
  }
  const tokens: PageToken[] = [1]
  const windowStart = Math.max(2, Math.min(page - 1, totalPages - 4))
  const windowEnd = Math.min(totalPages - 1, Math.max(page + 1, 5))

  if (windowStart > 2) tokens.push('ellipsis-prev')
  for (let n = windowStart; n <= windowEnd; n++) {
    tokens.push(n)
  }
  if (windowEnd < totalPages - 1) tokens.push('ellipsis-next')
  tokens.push(totalPages)
  return tokens
}

export default function Pagination({
  page,
  pageSize,
  total,
  itemCount,
  capped = false,
  pageSizeOptions = DEFAULT_PAGE_SIZE_OPTIONS,
  onPageChange,
  onPageSizeChange,
}: PaginationProps) {
  const countOnPage = itemCount ?? Math.max(0, Math.min(pageSize, total - (page - 1) * pageSize))
  if (total === 0 && countOnPage === 0) return null

  const totalPages = Math.max(Math.ceil(total / pageSize), page, 1)
  const first = countOnPage === 0 ? 0 : (page - 1) * pageSize + 1
  const last = countOnPage === 0 ? 0 : (page - 1) * pageSize + countOnPage

  const hasPrev = page > 1
  const hasNext = capped ? countOnPage >= pageSize : page < totalPages

  // Capped server feeds use block paging; exact totals use smart ellipsis with first/last page jumps.
  const BLOCK = 5
  const blockStart = Math.floor((page - 1) / BLOCK) * BLOCK + 1
  const blockEnd = Math.min(blockStart + BLOCK - 1, totalPages)
  const blockNums = Array.from({ length: blockEnd - blockStart + 1 }, (_, i) => blockStart + i)
  const moreBefore = blockStart > 1
  const moreAfter = blockEnd < totalPages || (capped && countOnPage >= pageSize)

  const exactTokens = capped ? [] : buildPageTokens(page, totalPages)

  return (
    <div className="pager-bar">
      <div className="pager-left">
        <span className="pager-info">
          {first > 0
            ? `Showing ${first.toLocaleString()}–${last.toLocaleString()} of ${total.toLocaleString()}${capped ? '+' : ''}`
            : `0 of ${total.toLocaleString()}`}
        </span>
        <div className="pager-size">
          <span>Rows per page</span>
          <Select
            size="sm"
            searchable={false}
            className="pager-size-select"
            ariaLabel="Rows per page"
            value={String(pageSize)}
            onChange={(v) => onPageSizeChange(Number(v))}
            options={pageSizeOptions.map((opt) => ({
              value: String(opt),
              label: String(opt),
            }))}
          />
        </div>
      </div>

      <div className="pages" role="navigation" aria-label="Pagination">
        <button
          type="button"
          className="btn btn-sm btn-secondary pager-nav-btn"
          disabled={!hasPrev}
          onClick={() => onPageChange(page - 1)}
        >
          <ChevronLeft size={14} />
          <span>Previous</span>
        </button>

        {capped ? (
          <>
            {moreBefore && (
              <button
                type="button"
                className="btn btn-sm btn-ghost pager-ellipsis-btn"
                aria-label={`Pages before ${blockStart}`}
                onClick={() => onPageChange(blockStart - 1)}
              >
                …
              </button>
            )}
            {blockNums.map((n) => (
              <button
                key={n}
                type="button"
                className={`page-num-btn ${n === page ? 'current' : ''}`}
                aria-current={n === page ? 'page' : undefined}
                onClick={() => onPageChange(n)}
              >
                {n}
              </button>
            ))}
            {moreAfter && (
              <button
                type="button"
                className="btn btn-sm btn-ghost pager-ellipsis-btn"
                aria-label={`Pages after ${blockEnd}`}
                onClick={() => onPageChange(blockEnd + 1)}
              >
                …
              </button>
            )}
          </>
        ) : (
          exactTokens.map((tok) =>
            typeof tok === 'number' ? (
              <button
                key={tok}
                type="button"
                className={`page-num-btn ${tok === page ? 'current' : ''}`}
                aria-current={tok === page ? 'page' : undefined}
                onClick={() => onPageChange(tok)}
              >
                {tok}
              </button>
            ) : (
              <span key={tok} className="pager-ellipsis" aria-hidden="true">
                …
              </span>
            ),
          )
        )}

        <button
          type="button"
          className="btn btn-sm btn-secondary pager-nav-btn"
          disabled={!hasNext}
          onClick={() => onPageChange(page + 1)}
        >
          <span>Next</span>
          <ChevronRight size={14} />
        </button>
      </div>
    </div>
  )
}
