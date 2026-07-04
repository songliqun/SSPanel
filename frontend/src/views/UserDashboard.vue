<template>
  <div class="user-dashboard">
    <!-- 个人信息卡片 -->
    <el-row :gutter="20">
      <el-col :span="12">
        <el-card>
          <template #header>
            <div style="display: flex; align-items: center; gap: 8px;">
              <el-icon><UserFilled /></el-icon>
              <span>个人信息</span>
            </div>
          </template>
          <el-descriptions :column="1" border>
            <el-descriptions-item label="用户名">{{ profile.username }}</el-descriptions-item>
            <el-descriptions-item label="状态">
              <el-tag :type="profile.isActive ? 'success' : 'info'">
                {{ profile.isActive ? '启用' : '禁用' }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="到期时间">
              {{ profile.expiresAt ? profile.expiresAt.split('T')[0] : '无限制' }}
            </el-descriptions-item>
          </el-descriptions>
        </el-card>
      </el-col>

      <el-col :span="12">
        <el-card>
          <template #header>
            <div style="display: flex; align-items: center; gap: 8px;">
              <el-icon><DataLine /></el-icon>
              <span>流量信息</span>
            </div>
          </template>
          <el-statistic title="已用流量" :value="trafficUsedGB">
            <template #prefix>
              <el-icon><Upload /></el-icon>
            </template>
            <template #suffix>{{ formatTrafficSuffix(trafficUsedGB) }}</template>
          </el-statistic>
          <el-divider />
          <el-statistic title="流量上限" :value="trafficLimitDisplay">
            <template #prefix>
              <el-icon><CircleCheckFilled /></el-icon>
            </template>
          </el-statistic>
          <div style="margin-top: 16px;">
            <el-progress
              :percentage="trafficPercent"
              :status="trafficPercent >= 100 ? 'exception' : trafficPercent >= 80 ? 'warning' : ''"
              :stroke-width="18"
              :text-inside="true"
            />
          </div>
        </el-card>
      </el-col>
    </el-row>

    <!-- 我的节点 -->
    <el-row :gutter="20" style="margin-top: 20px;">
      <el-col :span="24">
        <el-card>
          <template #header>
            <div style="display: flex; align-items: center; gap: 8px;">
              <el-icon><Connection /></el-icon>
              <span>我的节点</span>
            </div>
          </template>
          <el-table :data="myNodes" style="width: 100%;" v-loading="nodesLoading">
            <el-table-column label="节点名称" min-width="250">
              <template #default="{ row }">
                <span v-if="row.useParent && row.parentNodeName">
                  {{ row.parentNodeName }} → {{ row.node?.name || '' }}
                </span>
                <span v-else>{{ row.node?.name || '' }}</span>
              </template>
            </el-table-column>
            <el-table-column label="协议" width="100">
              <template #default="{ row }">
                <el-tag size="small">{{ formatProtocol(row.node.protocol) }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="传输方式" width="120">
              <template #default="{ row }">
                {{ row.node.transport || 'TCP' }}
              </template>
            </el-table-column>
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag :type="row.enable ? 'success' : 'info'" size="small">
                  {{ row.enable ? '启用' : '禁用' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="UUID" min-width="250">
              <template #default="{ row }">
                <span class="uuid-text">{{ row.uuid }}</span>
                <el-button size="small" link type="primary" @click="copyText(row.uuid)">
                  <el-icon><CopyDocument /></el-icon> 复制
                </el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-empty v-if="!nodesLoading && myNodes.length === 0" description="暂无分配节点" :image-size="80" />
        </el-card>
      </el-col>
    </el-row>

    <!-- 订阅地址 -->
    <el-row :gutter="20" style="margin-top: 20px;">
      <el-col :span="24">
        <el-card>
          <template #header>
            <div style="display: flex; align-items: center; gap: 8px;">
              <el-icon><Link /></el-icon>
              <span>订阅地址</span>
            </div>
          </template>
          <div v-loading="subLoading">
            <div v-if="subscriptionUrl" style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap;">
              <el-input v-model="subscriptionUrl" readonly style="flex: 1; min-width: 200px;" />
              <el-button type="primary" @click="copyText(subscriptionUrl)">
                <el-icon><CopyDocument /></el-icon> 复制订阅地址
              </el-button>
            </div>
            <el-empty v-else description="暂无订阅地址" :image-size="60" />
          </div>
        </el-card>
      </el-col>
    </el-row>

    <!-- 修改密码对话框 -->
    <el-dialog v-model="passwordDialogVisible" title="修改密码" width="400px">
      <el-form :model="passwordForm" label-width="100px">
        <el-form-item label="当前密码">
          <el-input v-model="passwordForm.oldPassword" type="password" show-password />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="passwordForm.newPassword" type="password" show-password />
        </el-form-item>
        <el-form-item label="确认新密码">
          <el-input v-model="passwordForm.confirmPassword" type="password" show-password />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="passwordDialogVisible = false">取消</el-button>
        <el-button type="primary" @click="handleChangePassword" :loading="passwordSubmitting">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { authAPI } from '@/api'
import { ElMessage } from 'element-plus'
import {
  UserFilled,
  DataLine,
  Connection,
  Link,
  Upload,
  CircleCheckFilled,
  CopyDocument,
} from '@element-plus/icons-vue'

const profile = ref({
  username: '',
  isActive: true,
  expiresAt: '',
  trafficUsed: 0,
  trafficLimit: 0,
})

const myNodes = ref<any[]>([])
const subscriptionUrl = ref('')
const nodesLoading = ref(false)
const subLoading = ref(false)

// 流量计算
const trafficUsedGB = computed(() => {
  if (!profile.value.trafficUsed) return 0
  return parseFloat((profile.value.trafficUsed / Math.pow(1024, 3)).toFixed(2))
})

const trafficLimitDisplay = computed(() => {
  if (!profile.value.trafficLimit) return '无限制'
  return (profile.value.trafficLimit / Math.pow(1024, 3)).toFixed(0) + ' GB'
})

const trafficPercent = computed(() => {
  if (!profile.value.trafficLimit || profile.value.trafficLimit === 0) return Math.min(trafficUsedGB.value, 100)
  return Math.min(parseFloat((trafficUsedGB.value / (profile.value.trafficLimit / Math.pow(1024, 3))) * 100), 100)
})

function formatTrafficSuffix(_val: number): string {
  return 'GB'
}

function formatProtocol(p: string): string {
  return (p || '').toUpperCase()
}

// 修改密码
const passwordDialogVisible = ref(false)
const passwordSubmitting = ref(false)
const passwordForm = ref({
  oldPassword: '',
  newPassword: '',
  confirmPassword: '',
})

function showChangePassword() {
  passwordForm.value = { oldPassword: '', newPassword: '', confirmPassword: '' }
  passwordDialogVisible.value = true
}

async function handleChangePassword() {
  if (passwordForm.value.newPassword !== passwordForm.value.confirmPassword) {
    ElMessage.error('两次输入的新密码不一致')
    return
  }
  passwordSubmitting.value = true
  try {
    await authAPI.changePassword({
      old_password: passwordForm.value.oldPassword,
      new_password: passwordForm.value.newPassword,
    })
    ElMessage.success('密码修改成功')
    passwordDialogVisible.value = false
  } catch (error) {
    console.error(error)
  } finally {
    passwordSubmitting.value = false
  }
}

// 复制文本
function copyText(text: string) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(() => {
      ElMessage.success('已复制到剪贴板')
    })
  } else {
    const ta = document.createElement('textarea')
    ta.value = text
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    document.body.removeChild(ta)
    ElMessage.success('已复制到剪贴板')
  }
}

// 加载数据
onMounted(async () => {
  // 加载个人资料
  try {
    const data = await authAPI.getProfile()
    profile.value = data as typeof profile.value
  } catch (error) {
    console.error('Failed to load profile:', error)
  }

  // 加载我的节点（使用新的个人 API）
  nodesLoading.value = true
  try {
    const data = await authAPI.getMyNodes()
    myNodes.value = Array.isArray(data) ? data : []
  } catch (error) {
    console.error('Failed to load my nodes:', error)
    myNodes.value = []
  } finally {
    nodesLoading.value = false
  }

  // 加载订阅地址
  subLoading.value = true
  try {
    const data = await authAPI.getMySubscriptionUrl()
    subscriptionUrl.value = (data as any).url || ''
  } catch (error) {
    console.error('Failed to load subscription URL:', error)
  } finally {
    subLoading.value = false
  }
})

// 暴露给父组件（MainLayout 调用修改密码）
defineExpose({ showChangePassword })
</script>

<style scoped>
.user-dashboard {
  padding: 20px;
}

.uuid-text {
  font-family: monospace;
  font-size: 13px;
  color: #606266;
  margin-right: 4px;
}
</style>
