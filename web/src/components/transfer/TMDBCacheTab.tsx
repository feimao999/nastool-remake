import { FormEvent, useId, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Database,
  ExternalLink,
  Pencil,
  RefreshCw,
  Search,
  Trash2,
  X,
} from 'lucide-react'
import { TMDBCacheEntry, TMDBCacheListResponse, apiRequest } from '@/lib/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

export function TMDBCacheTab() {
  const queryClient = useQueryClient()
  const editDialogRef = useRef<HTMLDialogElement>(null)
  const clearDialogRef = useRef<HTMLDialogElement>(null)
  const editTitleId = useId()
  const clearTitleId = useId()

  const [searchInput, setSearchInput] = useState('')
  const [searchTerm, setSearchTerm] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState<TMDBCacheEntry | null>(null)
  const [editTitle, setEditTitle] = useState('')
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  const pageSize = 30
  const cacheQuery = useQuery({
    queryKey: ['tmdb-cache', searchTerm, page],
    queryFn: () => {
      const qs = new URLSearchParams({
        page: String(page),
        pageSize: String(pageSize),
      })
      if (searchTerm.trim()) qs.set('search', searchTerm.trim())
      return apiRequest<TMDBCacheListResponse>(`/api/tmdb-cache?${qs.toString()}`)
    },
  })

  const updateTitleMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/tmdb-cache', {
        method: 'PUT',
        body: JSON.stringify({
          cacheKey: editing?.cacheKey || '',
          title: editTitle,
        }),
      }),
    onSuccess: async (res) => {
      editDialogRef.current?.close()
      setEditing(null)
      setFeedback({ ok: true, msg: res.message || '标题已更新' })
      await queryClient.invalidateQueries({ queryKey: ['tmdb-cache'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const deleteItemMutation = useMutation({
    mutationFn: (cacheKey: string) =>
      apiRequest<{ ok: boolean; message: string }>(
        `/api/tmdb-cache/item?key=${encodeURIComponent(cacheKey)}`,
        { method: 'DELETE' },
      ),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message || '已删除缓存条目' })
      await queryClient.invalidateQueries({ queryKey: ['tmdb-cache'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const clearAllMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/tmdb-cache', {
        method: 'DELETE',
      }),
    onSuccess: async (res) => {
      clearDialogRef.current?.close()
      setPage(1)
      setFeedback({ ok: true, msg: res.message || '已清空所有缓存' })
      await queryClient.invalidateQueries({ queryKey: ['tmdb-cache'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const data = cacheQuery.data
  const items = data?.items ?? []
  const total = data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  const handleSearch = (e: FormEvent) => {
    e.preventDefault()
    setPage(1)
    setSearchTerm(searchInput.trim())
  }

  const openEdit = (entry: TMDBCacheEntry) => {
    setEditing(entry)
    setEditTitle(entry.title)
    editDialogRef.current?.showModal()
  }

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle className="flex items-center gap-2 text-base">
              <Database className="h-4 w-4 text-[var(--color-accent)]" />
              TMDB 识别缓存
              <Badge variant="outline">{total} 条</Badge>
            </CardTitle>
            <CardDescription>
              持久化缓存已识别的片名与 TMDB 映射（含 AI 匹配结果），减少重复请求与费用。
              {data
                ? data.expireEnabled
                  ? `当前策略：${data.expireDays} 天无访问自动过期（命中自动顺延），可在「系统设置 -> 整理与分类」调整。`
                  : '当前策略：永不过期，可在「系统设置 -> 整理与分类」开启自动过期。'
                : ''}
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void cacheQuery.refetch()}
              disabled={cacheQuery.isFetching}
            >
              <RefreshCw className={cn('h-3.5 w-3.5', cacheQuery.isFetching && 'animate-spin')} />
              刷新
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => clearDialogRef.current?.showModal()}
              className="border-rose-500/40 text-rose-600 hover:bg-rose-500/10 dark:text-rose-400"
            >
              <Trash2 className="h-3.5 w-3.5" />
              清空 TMDB 缓存
            </Button>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          <form onSubmit={handleSearch} className="flex flex-wrap gap-2">
            <div className="relative flex-1 min-w-[200px]">
              <Search className="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-[var(--color-muted)]" />
              <Input
                value={searchInput}
                onChange={(e) => setSearchInput(e.target.value)}
                placeholder="搜索片名、原名或 TMDB ID..."
                className="pl-9"
              />
            </div>
            <Button type="submit" size="sm">
              搜索
            </Button>
            {searchTerm ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  setSearchInput('')
                  setSearchTerm('')
                  setPage(1)
                }}
              >
                重置
              </Button>
            ) : null}
          </form>

          {feedback ? (
            <p
              className={cn(
                'text-sm',
                feedback.ok
                  ? 'text-[light-dark(#047857,#6ee7b7)]'
                  : 'text-[light-dark(#be123c,#fda4af)]',
              )}
            >
              {feedback.msg}
            </p>
          ) : null}

          {cacheQuery.isPending ? (
            <div className="py-10 text-center text-sm text-[var(--color-muted)]">正在加载 TMDB 缓存...</div>
          ) : items.length === 0 ? (
            <div className="rounded-xl border border-dashed border-[var(--color-border)] py-12 text-center text-sm text-[var(--color-muted)]">
              {searchTerm ? '没有找到匹配的 TMDB 缓存记录' : '暂无 TMDB 缓存记录，执行识别或文件整理后会自动写入'}
            </div>
          ) : (
            <div className="overflow-x-auto rounded-xl border border-[var(--color-border)]">
              <table className="w-full text-left text-sm">
                <thead className="border-b border-[var(--color-border)] bg-[var(--color-elevated)]/60 text-xs text-[var(--color-muted)]">
                  <tr>
                    <th className="px-3 py-2.5">海报</th>
                    <th className="px-3 py-2.5">识别索引词</th>
                    <th className="px-3 py-2.5">匹配标题</th>
                    <th className="px-3 py-2.5">TMDB ID</th>
                    <th className="px-3 py-2.5">来源 / 过期时间</th>
                    <th className="px-3 py-2.5 text-right">操作</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--color-border)]">
                  {items.map((item) => {
                    const isMovie = item.mediaType === 'movie'
                    const tmdbUrl = `https://www.themoviedb.org/${isMovie ? 'movie' : 'tv'}/${item.tmdbId}`
                    return (
                      <tr key={item.cacheKey} className="hover:bg-[var(--color-elevated)]/30">
                        <td className="px-3 py-2">
                          {item.posterPath ? (
                            <img
                              src={`/api/media/tmdb-image?path=${encodeURIComponent(item.posterPath)}`}
                              alt={item.title}
                              loading="lazy"
                              className="h-14 w-10 rounded-md object-cover bg-[var(--color-elevated)]"
                            />
                          ) : (
                            <div className="flex h-14 w-10 items-center justify-center rounded-md bg-[var(--color-elevated)] text-[10px] text-[var(--color-muted)]">
                              无图
                            </div>
                          )}
                        </td>
                        <td className="px-3 py-2">
                          <div className="flex items-center gap-1.5">
                            <Badge variant="outline" className="text-[10px]">
                              {isMovie ? '电影' : '剧集'}
                            </Badge>
                            <span className="font-medium">{item.displayName || item.cacheKey}</span>
                          </div>
                          {item.originalTitle && item.originalTitle !== item.title ? (
                            <p className="mt-0.5 text-xs text-[var(--color-muted)]">{item.originalTitle}</p>
                          ) : null}
                        </td>
                        <td className="px-3 py-2">
                          <div className="font-medium">{item.title}</div>
                          {item.year ? (
                            <span className="text-xs text-[var(--color-muted)]">{item.year}</span>
                          ) : null}
                        </td>
                        <td className="px-3 py-2">
                          <a
                            href={tmdbUrl}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex items-center gap-1 font-mono text-xs text-[var(--color-accent)] hover:underline"
                          >
                            {item.tmdbId}
                            <ExternalLink className="h-3 w-3" />
                          </a>
                        </td>
                        <td className="px-3 py-2 text-xs text-[var(--color-muted)]">
                          <Badge variant={item.source === 'ai+tmdb' ? 'success' : 'outline'} className="text-[10px]">
                            {item.source === 'ai+tmdb' ? 'AI+TMDB' : 'TMDB'}
                          </Badge>
                          <p className="mt-1">
                            {item.expiresAt ? item.expiresAt.slice(0, 10) : '永不过期'}
                          </p>
                        </td>
                        <td className="px-3 py-2 text-right">
                          <div className="inline-flex items-center gap-1">
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              onClick={() => openEdit(item)}
                              title="修改该缓存的中文标题"
                            >
                              <Pencil className="h-3.5 w-3.5" />
                              改名
                            </Button>
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              onClick={() => deleteItemMutation.mutate(item.cacheKey)}
                              disabled={deleteItemMutation.isPending}
                              title="删除单条缓存"
                            >
                              <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                            </Button>
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}

          {totalPages > 1 ? (
            <div className="flex items-center justify-between pt-2 text-xs text-[var(--color-muted)]">
              <span>
                第 {page} / {totalPages} 页（共 {total} 条）
              </span>
              <div className="flex gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  上一页
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  下一页
                </Button>
              </div>
            </div>
          ) : null}
        </CardContent>
      </Card>

      {/* Edit Cached Title Modal */}
      <dialog ref={editDialogRef} aria-labelledby={editTitleId} closedby="any" className="app-dialog w-[min(92vw,28rem)]">
        <form
          onSubmit={(e) => {
            e.preventDefault()
            updateTitleMutation.mutate()
          }}
          className="space-y-4 p-5"
        >
          <div className="flex items-center justify-between">
            <h3 id={editTitleId} className="text-base font-semibold">
              修改 TMDB 缓存标题
            </h3>
            <Button type="button" size="sm" variant="ghost" onClick={() => editDialogRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>
          <p className="text-xs text-[var(--color-muted)]">
            修改后，后续命中该缓存的剧集或电影将按新标题重命名整理。
          </p>
          <div className="space-y-1.5">
            <label htmlFor="tmdb-cache-title-input" className="text-xs font-medium">
              缓存标题
            </label>
            <Input
              id="tmdb-cache-title-input"
              value={editTitle}
              onChange={(e) => setEditTitle(e.target.value)}
              required
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button type="button" size="sm" variant="outline" onClick={() => editDialogRef.current?.close()}>
              取消
            </Button>
            <Button type="submit" size="sm" disabled={updateTitleMutation.isPending}>
              {updateTitleMutation.isPending ? '保存中...' : '保存标题'}
            </Button>
          </div>
        </form>
      </dialog>

      {/* Confirm Clear All Cache Modal */}
      <dialog ref={clearDialogRef} aria-labelledby={clearTitleId} closedby="any" className="app-dialog w-[min(92vw,28rem)]">
        <div className="space-y-4 p-5">
          <div className="flex items-center justify-between">
            <h3 id={clearTitleId} className="text-base font-semibold">
              确认清空 TMDB 缓存？
            </h3>
            <Button type="button" size="sm" variant="ghost" onClick={() => clearDialogRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>
          <p className="text-sm text-[var(--color-muted)]">
            清空后会一并清理持久化 TMDB 缓存、内存详情缓存与 Tavily 搜索缓存。可解决 TMDB 改名或历史误识别问题，但后续识别会重新查询 TMDB。
          </p>
          <div className="flex justify-end gap-2">
            <Button type="button" size="sm" variant="outline" onClick={() => clearDialogRef.current?.close()}>
              取消
            </Button>
            <Button
              type="button"
              size="sm"
              onClick={() => clearAllMutation.mutate()}
              disabled={clearAllMutation.isPending}
              className="bg-rose-600 text-white hover:bg-rose-700"
            >
              {clearAllMutation.isPending ? '清空中...' : '确认清空'}
            </Button>
          </div>
        </div>
      </dialog>
    </div>
  )
}
