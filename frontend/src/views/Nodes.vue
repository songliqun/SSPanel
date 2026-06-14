<template>
  <div class="nodes">
    <el-card>
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>节点管理</span>
          <el-button type="primary" @click="showAddDialog">添加节点</el-button>
        </div>
      </template>

      <el-table :data="nodes" style="width: 100%">
        <el-table-column prop="id" label="ID" width="60" />
        <el-table-column prop="name" label="名称" width="120" />
        <el-table-column prop="protocol" label="协议" width="100">
          <template #default="{ row }">
            <el-tag>{{ row.protocol.toUpperCase() }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="address" label="地址" width="150" />
        <el-table-column prop="port" label="端口" width="80" />
        <el-table-column prop="transport" label="传输" width="80" />
        <el-table-column prop="tls" label="TLS" width="60">
          <template #default="{ row }">
            <el-tag :type="row.tls ? 'success' : 'info'" size="small">{{ row.tls ? '是' : '否' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="enable" label="状态" width="80">
          <template #default="{ row }">
            <el-switch v-model="row.enable" @change="toggleNode(row)" />
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" width="150" />
        <el-table-column label="操作" width="200">
          <template #default="{ row }">
            <el-button size="small" @click="showEditDialog(row)">编辑</el-button>
            <el-button size="small" type="primary" @click="copyLink(row)">链接</el-button>
            <el-button size="small" type="danger" @click="deleteNode(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="isEdit ? '编辑节点' : '添加节点'" width="600px">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item label="节点名称" prop="name">
          <el-input v-model="form.name" />
        </el-form-item>
        <el-form-item label="服务器" prop="serverId">
          <el-select v-model="form.serverId" placeholder="选择服务器">
            <el-option v-for="s in serverList" :key="s.id" :label="s.name" :value="s.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="用户" prop="ownerId">
          <el-select v-model="form.ownerId" placeholder="选择用户">
            <el-option v-for="u in userList" :key="u.id" :label="u.username" :value="u.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="协议" prop="protocol">
          <el-select v-model="form.protocol">
            <el-option label="VMess" value="vmess" />
            <el-option label="VLESS" value="vless" />
            <el-option label="Trojan" value="trojan" />
            <el-option label="Shadowsocks" value="shadowsocks" />
          </el-select>
        </el-form-item>
        <el-form-item label="地址" prop="address">
          <el-input v-model="form.address" placeholder="默认使用服务器地址" />
        </el-form-item>
        <el-form-item label="端口" prop="port">
          <el-input-number v-model="form.port" :min="1" :max="65535" />
        </el-form-item>
        <el-form-item label="Alter ID" prop="alterId">
          <el-input-number v-model="form.alterId" :min="0" />
        </el-form-item>
        <el-form-item label="传输" prop="transport">
          <el-select v-model="form.transport">
            <el-option label="TCP" value="tcp" />
            <el-option label="WebSocket" value="ws" />
            <el-option label="HTTP/2" value="h2" />
            <el-option label="gRPC" value="grpc" />
          </el-select>
        </el-form-item>
        <el-form-item label="WS 路径" v-if="form.transport === 'ws'">
          <el-input v-model="form.path" placeholder="/ws" />
        </el-form-item>
        <el-form-item label="Host" v-if="form.transport === 'ws'">
          <el-input v-model="form.host" placeholder="域名" />
        </el-form-item>
        <el-form-item label="TLS">
          <el-switch v-model="form.tls" />
        </el-form-item>
        <el-form-item label="SNI" v-if="form.tls">
          <el-input v-model="form.sni" placeholder="Server Name Indication" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.remark" type="textarea" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitForm" :loading="submitting">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue'
import { nodeAPI, serverAPI, userAPI } from '@/api'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'

const nodes = ref<any[]>([])
const serverList = ref<any[]>([])
const userList = ref<any[]>([])
const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(0)
const submitting = ref(false)

const form = reactive({
  name: '',
  serverId: undefined,
  ownerId: undefined,
  protocol: 'vmess',
  address: '',
  port: 10086,
  alterId: 0,
  transport: 'tcp',
  path: '',
  host: '',
  tls: false,
  sni: '',
  remark: '',
  enable: true,
})

const rules = reactive<FormRules>({
  name: [{ required: true, message: '请输入节点名称', trigger: 'blur' }],
  serverId: [{ required: true, message: '请选择服务器', trigger: 'change' }],
  protocol: [{ required: true, message: '请选择协议', trigger: 'change' }],
  port: [{ required: true, message: '请输入端口', trigger: 'blur' }],
})

const formRef = ref<FormInstance>()

onMounted(async () => {
  await Promise.all([loadNodes(), loadServers(), loadUsers()])
})

async function loadNodes() {
  try {
    nodes.value = await nodeAPI.list()
  } catch (error) {
    console.error(error)
  }
}

async function loadServers() {
  try {
    serverList.value = await serverAPI.list()
  } catch (error) {
    console.error(error)
  }
}

async function loadUsers() {
  try {
    userList.value = await userAPI.list()
  } catch (error) {
    console.error(error)
  }
}

function showAddDialog() {
  isEdit.value = false
  Object.assign(form, {
    name: '',
    serverId: undefined,
    ownerId: undefined,
    protocol: 'vmess',
    address: '',
    port: 10086,
    alterId: 0,
    transport: 'tcp',
    path: '',
    host: '',
    tls: false,
    sni: '',
    remark: '',
    enable: true,
  })
  dialogVisible.value = true
}

function showEditDialog(row: any) {
  isEdit.value = true
  editingId.value = row.id
  Object.assign(form, {
    name: row.name,
    serverId: row.serverId,
    ownerId: row.ownerId,
    protocol: row.protocol,
    address: row.address,
    port: row.port,
    alterId: row.alterId || 0,
    transport: row.transport,
    path: row.path,
    host: row.host,
    tls: row.tls,
    sni: row.sni,
    remark: row.remark,
    enable: row.enable !== undefined ? row.enable : true,
  })
  dialogVisible.value = true
}

async function submitForm() {
  if (!formRef.value) return
  await formRef.value.validate(async (valid) => {
    if (valid) {
      submitting.value = true
      try {
        if (isEdit.value) {
          await nodeAPI.update(editingId.value, form)
          ElMessage.success('节点更新成功')
        } else {
          await nodeAPI.create(form)
          ElMessage.success('节点添加成功')
        }
        dialogVisible.value = false
        loadNodes()
      } catch (error) {
        console.error(error)
      } finally {
        submitting.value = false
      }
    }
  })
}

async function toggleNode(row: any) {
  try {
    await nodeAPI.toggle(row.id)
    ElMessage.success('节点状态已更新')
  } catch (error) {
    console.error(error)
  }
}

function copyLink(row: any) {
  const link = generateLink(row)
  navigator.clipboard.writeText(link)
  ElMessage.success('链接已复制到剪贴板')
}

function generateLink(node: any): string {
  const protocol = node.protocol
  const address = node.address || 'example.com'
  const port = node.port
  
  if (protocol === 'vmess') {
    // VMess 使用 base64 编码的 JSON
    const config = {
      v: '2',
      ps: node.remark || node.name,
      add: address,
      port: port,
      id: '', // 需要从 NodeUser 获取
      aid: node.alterId || 0,
      net: node.transport,
      type: 'none',
      host: node.host || '',
      path: node.path || '',
      tls: node.tls ? 'tls' : '',
    }
    return `vmess://${btoa(JSON.stringify(config))}`
  }
  
  return `${protocol}://${address}:${port}`
}

async function deleteNode(row: any) {
  await ElMessageBox.confirm('确定要删除该节点吗？', '提示', {
    type: 'warning',
  })
  try {
    await nodeAPI.delete(row.id)
    ElMessage.success('节点删除成功')
    loadNodes()
  } catch (error) {
    console.error(error)
  }
}
</script>

<style scoped>
.nodes {
  padding: 20px;
}
</style>
