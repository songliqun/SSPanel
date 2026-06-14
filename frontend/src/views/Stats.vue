<template>
  <div class="stats">
    <el-row :gutter="20">
      <el-col :span="12">
        <el-card>
          <template #header>用户流量统计</template>
          <el-table :data="userStats" style="width: 100%">
            <el-table-column prop="username" label="用户名" width="150" />
            <el-table-column prop="trafficUsed" label="已用流量" width="120">
              <template #default="{ row }">
                {{ formatTraffic(row.trafficUsed) }}
              </template>
            </el-table-column>
            <el-table-column prop="trafficLimit" label="流量限制">
              <template #default="{ row }">
                {{ row.trafficLimit === 0 ? '无限制' : formatTraffic(row.trafficLimit) }}
              </template>
            </el-table-column>
            <el-table-column label="使用率" width="120">
              <template #default="{ row }">
                <el-progress
                  :percentage="row.trafficLimit === 0 ? 0 : Math.round((row.trafficUsed / row.trafficLimit) * 100)"
                  :color="getProgressColor(row.trafficUsed, row.trafficLimit)"
                />
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>
      <el-col :span="12">
        <el-card>
          <template #header>流量趋势</template>
          <div class="chart-placeholder">
            <p>流量趋势图表区域</p>
            <p style="color: #999; font-size: 12px">可使用 ECharts 等图表库实现</p>
          </div>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { statsAPI } from '@/api'

const userStats = ref<any[]>([])

onMounted(async () => {
  try {
    userStats.value = await statsAPI.getUserStats()
  } catch (error) {
    console.error(error)
  }
})

function formatTraffic(bytes: number): string {
  if (bytes === 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

function getProgressColor(used: number, limit: number): string {
  const percentage = (used / limit) * 100
  if (percentage >= 90) return '#f56c6c'
  if (percentage >= 70) return '#e6a23c'
  return '#409EFF'
}
</script>

<style scoped>
.stats {
  padding: 20px;
}

.chart-placeholder {
  height: 300px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: center;
  color: #666;
}
</style>
