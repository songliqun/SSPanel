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

interface TimelinePoint {
  time: string
  speed: number // bytes/s，后端计算的速率值
}

interface TimelineSeries {
  nodeId: number
  nodeName: string
  server: string
  data: TimelinePoint[]
}

async function loadTrafficTimeline() {
  try {
    const timelineData = await statsAPI.getTrafficTimeline()
    const series = (timelineData as any)?.series || []
    const hasData = series.some((s: TimelineSeries) => s.data && s.data.length > 0)
    if (hasData) {
      chartDataLoaded.value = true
      nextTick(() => {
        if (chartRef.value && !chartInstance) {
          chartInstance = echarts.init(chartRef.value)
        }
        renderChart(series)
      })
    }
  } catch (error) {
    console.error('Failed to load traffic timeline:', error)
  }
}

function renderChart(seriesList: TimelineSeries[]) {
  if (!chartInstance) return

  const colorPalette = ['#5470c6', '#91cc75', '#fac858', '#ee6666', '#73c0de', '#3ba272', '#fc8452', '#9a60b4']

  // 收集所有原始时间点（格式：HH:mm:ss，原始快照数据）
  const rawTimeSet = new Set<string>()
  seriesList.forEach(s => s.data.forEach(p => rawTimeSet.add(p.time)))
  const times = Array.from(rawTimeSet).sort()

  if (times.length === 0) {
    chartInstance.clear()
    return
  }

  // 直接使用原始快照数据，无需降采样（~864个点 ECharts 可轻松渲染）
  const series: EChartsOption['series'] = []
  seriesList.forEach((s, idx) => {
    const color = colorPalette[idx % colorPalette.length]
    // 将节点数据按时间轴对齐，缺失点用 null（ECharts 会自动断线处理）
    const dataMap = new Map(s.data.map(p => [p.time, p.speed]))
    const data = times.map(ts => dataMap.get(ts) ?? null)

    series.push({
      name: `${s.server} - ${s.nodeName}`,
      type: 'line',
      data,
      smooth: true,
      connectNulls: true,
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
        let tip = `<b>${params[0].axisValue}</b><br/>`
        params.forEach((p: any) => {
          if (p.value !== null && p.value !== undefined && p.value > 0) {
            tip += `${p.marker} ${p.seriesName}: ${formatSpeed(p.value)}<br/>`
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
      type: 'category',
      data: times,
      boundaryGap: false,
      axisLabel: {
        // 根据时间点数量动态调整标签间隔
        interval: times.length > 60 ? Math.floor(times.length / 12) : times.length > 20 ? 3 : 1,
        rotate: times.length > 30 ? 30 : 0,
        formatter: (val: string) => val,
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
  await loadTrafficTimeline()

  // 每 30 秒自动刷新流量图表数据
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
