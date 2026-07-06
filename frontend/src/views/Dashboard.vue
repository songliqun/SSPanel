<template>
  <div class="dashboard">
    <el-row :gutter="20">
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="总用户数" :value="stats.totalUsers">
            <template #prefix>
              <el-icon><User /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="服务器数" :value="stats.totalServers">
            <template #prefix>
              <el-icon><Monitor /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="节点数" :value="stats.totalNodes">
            <template #prefix>
              <el-icon><Connection /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="在线节点" :value="stats.onlineNodes">
            <template #prefix>
              <el-icon><CircleCheckFilled /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
    </el-row>

    <el-card style="margin-top: 20px">
      <template #header>节点流量统计</template>
      <div v-if="chartDataLoaded" ref="chartRef" class="traffic-chart"></div>
      <el-empty v-else description="暂无流量数据，等待节点上报..." :image-size="80" />
    </el-card>

    <el-card style="margin-top: 20px">
      <template #header>服务器状态</template>
      <el-table v-if="serverStatus.length > 0" :data="serverStatus" style="width: 100%">
        <el-table-column prop="name" label="服务器名称" />
        <el-table-column prop="isOnline" label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.isOnline ? 'success' : 'danger'">
              {{ row.isOnline ? '在线' : '离线' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="isEnabled" label="启用" width="100">
          <template #default="{ row }">
            <el-tag :type="row.isEnabled ? 'success' : 'info'">
              {{ row.isEnabled ? '已启用' : '已禁用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="traffic24h" label="24小时流量" min-width="140">
          <template #default="{ row }">
            {{ formatTraffic(row.traffic24h) }}
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-else description="暂无服务器" :image-size="80" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted, nextTick } from 'vue'
import { statsAPI, serverAPI } from '@/api'
import * as echarts from 'echarts'
import type { EChartsOption } from 'echarts'
import { User, Monitor, Connection, CircleCheckFilled } from '@element-plus/icons-vue'

interface OverviewStats {
  totalUsers: number
  totalServers: number
  totalNodes: number
  onlineNodes: number
}

interface ServerStatus {
  id: number
  name: string
  isOnline: boolean
  isEnabled: boolean
  traffic24h: number
}

function formatTraffic(value: number | string): string {
  const bytes = typeof value === 'string' ? parseFloat(value) : Number(value)
  if (isNaN(bytes) || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const k = 1024
  const i = Math.max(0, Math.min(Math.floor(Math.log(bytes) / Math.log(k)), units.length - 1))
  const val = bytes / Math.pow(k, i)
  return val.toFixed(2) + ' ' + units[i]
}

function formatSpeed(bytesPerSec: number): string {
  if (isNaN(bytesPerSec) || bytesPerSec <= 0) return '0 B/s'
  const k = 1024
  const units = ['B/s', 'KB/s', 'MB/s', 'GB/s', 'TB/s']
  const i = Math.max(0, Math.min(Math.floor(Math.log(bytesPerSec) / Math.log(k)), units.length - 1))
  const val = bytesPerSec / Math.pow(k, i)
  return val.toFixed(2) + ' ' + units[i]
}

/**
 * 将原始（不均匀）时间序列插值为固定间隔的均匀数据点。
 * 遇到超过 maxGapMs 的空档时 speed=NaN，用于在图表中断开连线，避免节点离线时画出虚假过渡线。
 * @param data 原始数据点（必须已按 timestamp 升序排列）
 * @param intervalMs 目标采样间隔（毫秒），默认 30 秒
 * @param maxGapMs 最大允许的空档时间（毫秒），超过则断开，默认 5 分钟
 */
function interpolateTimeline(data: TimelinePoint[], intervalMs: number = 30_000, maxGapMs: number = 5 * 60_000): TimelinePoint[] {
  if (data.length === 0) return []

  const result: TimelinePoint[] = []
  let ts = Math.floor(data[0].timestamp / intervalMs) * intervalMs
  const endTs = data[data.length - 1].timestamp

  let i = 0 // data 指针
  while (ts <= endTs) {
    // 前进指针到 data[i].timestamp >= ts
    while (i < data.length - 1 && data[i + 1].timestamp <= ts) {
      i++
    }

    const prev = data[i]
    const next = i < data.length - 1 ? data[i + 1] : null

    if (!next || ts > next.timestamp) {
      // 已超出范围或无后续点，用最后一个已知值填充到末尾
      result.push({ timestamp: ts, speed: prev.speed })
    } else if (ts <= prev.timestamp && Math.abs(ts - prev.timestamp) < intervalMs / 2) {
      // 正好落在已知点上（容差半个间隔）
      result.push({ timestamp: ts, speed: prev.speed })
    } else if (prev.timestamp > ts) {
      // ts 在第一个数据点之前，用首个数据点填充
      result.push({ timestamp: ts, speed: prev.speed })
    } else {
      const gap = next.timestamp - prev.timestamp
      if (gap > maxGapMs) {
        // 空档过大（节点离线），speed=NaN → ECharts 自动断线
        result.push({ timestamp: ts, speed: NaN })
      } else {
        // 线性插值
        const ratio = (ts - prev.timestamp) / gap
        const speed = prev.speed + (next.speed - prev.speed) * ratio
        result.push({ timestamp: ts, speed })
      }
    }

    ts += intervalMs
  }

  return result
}

const stats = ref<OverviewStats>({
  totalUsers: 0,
  totalServers: 0,
  totalNodes: 0,
  onlineNodes: 0,
})

const serverStatus = ref<ServerStatus[]>([])
const chartRef = ref<HTMLDivElement | null>(null)
const chartDataLoaded = ref(false)
let chartInstance: echarts.ECharts | null = null
let refreshTimer: ReturnType<typeof setInterval> | null = null

// 浏览器缓存：页面刷新后恢复已有数据，只拉增量
const TIMELINE_CACHE_KEY = 'dashboard_timeline_cache'

interface TimelineCache {
  lastFetchTime: number
  series: TimelineSeries[]
}

function loadTimelineCache(): TimelineCache | null {
  try {
    const raw = localStorage.getItem(TIMELINE_CACHE_KEY)
    if (!raw) return null
    const cache: TimelineCache = JSON.parse(raw)
    // 缓存超过24h视为过期，丢弃重新拉取
    if (Date.now() - cache.lastFetchTime > 25 * 60 * 60 * 1000) {
      localStorage.removeItem(TIMELINE_CACHE_KEY)
      return null
    }
    return cache
  } catch {
    return null
  }
}

function saveTimelineCache(cache: TimelineCache): void {
  try {
    localStorage.setItem(TIMELINE_CACHE_KEY, JSON.stringify(cache))
  } catch {
    // localStorage 满时静默忽略，不影响功能
  }
}

interface TimelinePoint {
  timestamp: number // Unix 毫秒（前端自动转本地时区）
  speed: number     // bytes/s，后端计算的速率值
}

interface TimelineSeries {
  nodeId: number
  nodeName: string
  server: string
  data: TimelinePoint[]
}

// 从缓存恢复或初始化为空
const cache = loadTimelineCache()
let lastFetchTime = cache?.lastFetchTime ?? 0
const timelineSeries = ref<TimelineSeries[]>(cache?.series ?? [])

async function loadTrafficTimeline(isInitial: boolean = false) {
  try {
    const sinceTs = lastFetchTime || undefined
    const timelineData = await statsAPI.getTrafficTimeline(sinceTs)
    const newSeries = ((timelineData as any)?.series || []) as TimelineSeries[]

    if (lastFetchTime === 0) {
      // 首次加载（无缓存）：全量数据，记录最新时间戳
      let maxTs = 0
      newSeries.forEach((s: TimelineSeries) => s.data.forEach((p: TimelinePoint) => {
        if (p.timestamp > maxTs) maxTs = p.timestamp
      }))
      lastFetchTime = maxTs

      timelineSeries.value = newSeries
    } else {
      // 增量刷新：追加新数据到对应 series，移除超过24h的旧数据
      const cutoff = Date.now() - 24 * 60 * 60 * 1000

      newSeries.forEach((newS: TimelineSeries) => {
        let target = timelineSeries.value.find(s => s.nodeId === newS.nodeId)
        if (target) {
          target.data.push(...newS.data)
        } else {
          const entry: TimelineSeries = { ...newS, data: [...newS.data] }
          timelineSeries.value.push(entry)
        }
      })

      // 过滤过期数据，按时间排序
      timelineSeries.value.forEach((s: TimelineSeries) => {
        s.data = s.data.filter((p: TimelinePoint) => p.timestamp >= cutoff).sort((a: TimelinePoint, b: TimelinePoint) => a.timestamp - b.timestamp)
      })
      timelineSeries.value = timelineSeries.value.filter((s: TimelineSeries) => s.data.length > 0)

      // 更新最新时间戳
      let maxTs = lastFetchTime
      newSeries.forEach((s: TimelineSeries) => s.data.forEach((p: TimelinePoint) => {
        if (p.timestamp > maxTs) maxTs = p.timestamp
      }))
      lastFetchTime = maxTs
    }

    // 写入缓存（包含最新时间戳 + 当前系列数据）
    saveTimelineCache({ lastFetchTime, series: timelineSeries.value })

    // 渲染图表
    if (isInitial) {
      chartDataLoaded.value = true
      nextTick(() => {
        if (chartRef.value && !chartInstance) {
          chartInstance = echarts.init(chartRef.value)
        }
        renderChart(timelineSeries.value)
      })
    } else {
      renderChart(timelineSeries.value)
    }
  } catch (error) {
    console.error('Failed to load traffic timeline:', error)
  }
}


function renderChart(seriesList: TimelineSeries[]) {
  if (!chartInstance) return

  const colorPalette = ['#5470c6', '#91cc75', '#fac858', '#ee6666', '#73c0de', '#3ba272', '#fc8452', '#9a60b4']

  // 收集所有时间戳，确定 X 轴范围
  let minTime = Infinity
  let maxTime = -Infinity
  seriesList.forEach(s => s.data.forEach(p => {
    if (p.timestamp < minTime) minTime = p.timestamp
    if (p.timestamp > maxTime) maxTime = p.timestamp
  }))

  if (minTime === Infinity || maxTime === -Infinity) {
    chartInstance.clear()
    return
  }

  // 构建 series：对原始数据做插值，生成均匀间隔的数据点后再传给 ECharts
  const series: EChartsOption['series'] = []
  seriesList.forEach((s, idx) => {
    const color = colorPalette[idx % colorPalette.length]
    // 客户端线性插值：将不均匀的原始数据点 → 固定 30 秒间隔的均匀数据点
    const interpolated = interpolateTimeline(s.data)
    const data: Array<[number, number | null]> = []
    for (const p of interpolated) {
      if (Number.isNaN(p.speed)) {
        // NaN → [timestamp, null]，ECharts 遇到 null 值自动断线
        data.push([p.timestamp, null])
      } else {
        data.push([p.timestamp, p.speed])
      }
    }

    series.push({
      name: `${s.server} - ${s.nodeName}`,
      type: 'line',
      data,
      smooth: true,
      symbol: 'none',
      lineStyle: { color, width: 2 },
      areaStyle: {
        color: color,
        opacity: 0.1,
      },
    })
  })

  const option: EChartsOption = {
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'cross' },
      formatter: (params: any) => {
        if (!Array.isArray(params)) return ''
        const date = new Date(params[0].axisValue)
        let tip = `<b>${date.toLocaleTimeString('zh-CN', { hour12: false })}</b><br/>`
        params.forEach((p: any) => {
          if (p.value !== null && p.value !== undefined && p.value[1] > 0) {
            tip += `${p.marker} ${p.seriesName}: ${formatSpeed(p.value[1])}<br/>`
          }
        })
        return tip
      },
    },
    legend: {
      data: seriesList.map(s => `${s.server} - ${s.nodeName}`),
      type: 'scroll',
    },
    grid: {
      left: 30,
      right: 30,
      top: 60,
      bottom: 40,
      containLabel: true,
    },
    xAxis: {
      type: 'time',
      min: minTime,
      max: maxTime,
      axisLabel: {
        formatter: (val: number) => new Date(val).toLocaleTimeString('zh-CN', { hour12: false }),
      },
    },
    yAxis: {
      type: 'value',
      name: '速度 (bytes/s)',
      axisLabel: {
        formatter: (val: any) => formatSpeed(parseFloat(String(val ?? '0'))),
      },
    },
    series,
  }

  chartInstance.setOption(option, true)
}

onMounted(async () => {
  // 加载概览统计
  try {
    const data = await statsAPI.getOverview()
    stats.value = data as OverviewStats
  } catch (error) {
    console.error('Failed to load overview stats:', error)
  }

  // 加载服务器状态与24小时流量
  try {
    const [servers, traffic24h] = await Promise.all([
      serverAPI.list(),
      statsAPI.getServerTraffic24h(),
    ])

    // 构建流量 map: serverId -> traffic24h
    const trafficMap = new Map<number, number>()
    if (Array.isArray(traffic24h)) {
      (traffic24h as Array<{ serverId: number; traffic24h: number }>).forEach((t) => {
        trafficMap.set(t.serverId, t.traffic24h)
      })
    }

    serverStatus.value = Array.isArray(servers)
      ? servers.map((s: { id: number; name: string; isOnline: boolean; isEnabled: boolean }) => ({
          id: s.id,
          name: s.name,
          isOnline: s.isOnline,
          isEnabled: s.isEnabled,
          traffic24h: trafficMap.get(s.id) ?? 0,
        }))
      : []
  } catch (error) {
    console.error('Failed to load server status:', error)
  }

  // 加载流量时间线数据
  if (timelineSeries.value.length > 0 && lastFetchTime > 0) {
    // 有缓存：先渲染缓存（图表秒出），后台拉增量更新
    chartDataLoaded.value = true
    nextTick(() => {
      if (chartRef.value && !chartInstance) {
        chartInstance = echarts.init(chartRef.value)
      }
      renderChart(timelineSeries.value)
    })
    loadTrafficTimeline(false)
  } else {
    // 无缓存：拉取全量数据后渲染
    await loadTrafficTimeline(true)
  }

  // 每 30 秒自动刷新流量图表数据（增量）
  refreshTimer = setInterval(loadTrafficTimeline, 30000)

  // 响应式窗口大小变化
  const handleResize = () => chartInstance?.resize()
  window.addEventListener('resize', handleResize)
})

onUnmounted(() => {
  if (refreshTimer) {
    clearInterval(refreshTimer)
    refreshTimer = null
  }
  window.removeEventListener('resize', () => chartInstance?.resize())
  chartInstance?.dispose()
})
</script>

<style scoped>
.dashboard {
  padding: 20px;
}

.stat-card {
  text-align: center;
}

.traffic-chart {
  width: 100%;
  height: 400px;
}
</style>
