import { Link } from 'react-router-dom'
import { ArrowLeft, Construction } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

interface PlaceholderPageProps {
  title: string
  phase: string
  description: string
  highlights: string[]
}

export function PlaceholderPage({ title, phase, description, highlights }: PlaceholderPageProps) {
  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-center gap-3">
        <h1 className="text-2xl font-bold tracking-tight">{title}</h1>
        <Badge variant="outline">{phase}</Badge>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Construction className="h-5 w-5 text-[var(--color-accent)]" />
            模块将在 {phase} 实装
          </CardTitle>
          <CardDescription>{description}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <ul className="list-disc space-y-1.5 pl-5 text-sm text-[var(--color-muted)]">
            {highlights.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
          <div>
            <Link
              to="/"
              className="inline-flex items-center gap-1.5 text-sm font-medium text-[var(--color-accent)] hover:underline"
            >
              <ArrowLeft className="h-4 w-4" />
              返回首页看板
            </Link>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
