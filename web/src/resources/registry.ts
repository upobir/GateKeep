import type { ReactNode } from 'react'
import { awsCliPlugin } from './aws.tsx'
import { clickhousePlugin } from './clickhouse.tsx'
import { httpPlugin } from './http.tsx'
import { mockPlugin } from './mock.tsx'
import { mongodbPlugin } from './mongodb.tsx'
import { mysqlPlugin } from './mysql.tsx'
import { postgresPlugin } from './postgres.tsx'
import { redisPlugin } from './redis.tsx'
import { jsonResult, rawJSON, type View } from './views.tsx'

export type ResourceValues = {
  config: Record<string, string>
  secrets: Record<string, string>
  savedSecrets: boolean
  onConfig: (name: string, value: string) => void
  onSecret: (name: string, value: string) => void
}

export type ResourceDetails = {
  config: Record<string, string>
  hasSecrets: boolean
}

// A resource type adds its view and form here, and a matching backend plugin.
// The views are only for the approval screen. The first one is the default.
export type ResourcePlugin = {
  type: string
  label: string
  View: (props: ResourceDetails) => ReactNode
  Form: (props: ResourceValues) => ReactNode
  commandViews: View[]
  resultViews: View[]
}

export function commandViews(type: string) {
  return pluginFor(type)?.commandViews ?? [rawJSON]
}

export function resultViews(type: string) {
  return pluginFor(type)?.resultViews ?? [jsonResult]
}

export const resourcePlugins: ResourcePlugin[] = [mysqlPlugin, postgresPlugin, clickhousePlugin, mongodbPlugin, redisPlugin, httpPlugin, awsCliPlugin, mockPlugin]

export function pluginFor(type: string): ResourcePlugin | undefined {
  return resourcePlugins.find((item) => item.type === type)
}

export function resourceLabel(type: string | undefined, name: string) {
  if (!type) {
    return name
  }
  const typeLabel = pluginFor(type)?.label ?? type
  return `${typeLabel} / ${name}`
}
