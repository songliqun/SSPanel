<template>
  <div class="settings-page">
    <el-card>
      <template #header>订阅模板设置</template>
      <el-form label-width="120px" v-loading="loading">
        <el-form-item label="Free URL" v-if="templateHasFreeUrl">
          <el-input
            v-model="freeUrl"
            placeholder="输入代理提供商的订阅地址"
            style="width: 100%; max-width: 500px"
          />
          <div style="color: #999; font-size: 12px; margin-top: 4px;">
            该地址将替换订阅模板中的 {{ placeholderText }} 占位符
          </div>
        </el-form-item>
        <el-form-item v-else>
          <el-alert type="info" :closable="false" show-icon>
            当前订阅模板不包含 {{ placeholderText }} 占位符
          </el-alert>
        </el-form-item>
      </el-form>
      <el-button type="primary" @click="handleSave" :loading="saving">保存</el-button>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { settingsAPI } from '@/api'

const freeUrl = ref('')
const templateHasFreeUrl = ref(false)
const loading = ref(false)
const saving = ref(false)
const placeholderText = computed(() => '{{free_url}}')

onMounted(async () => {
  loading.value = true
  try {
    const res = await settingsAPI.getSettings()
    freeUrl.value = res.free_url || ''
    templateHasFreeUrl.value = res.template_has_free_url === true
  } catch (error) {
    console.error('Failed to load settings:', error)
    ElMessage.error('加载设置失败')
  } finally {
    loading.value = false
  }
})

const handleSave = async () => {
  saving.value = true
  try {
    await settingsAPI.updateSettings({ free_url: freeUrl.value })
    ElMessage.success('保存成功')
  } catch (error) {
    console.error('Failed to save settings:', error)
    ElMessage.error('保存失败')
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.settings-page {
  padding: 0;
}
</style>
