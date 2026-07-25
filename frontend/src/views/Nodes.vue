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
        <el-table-column prop="protocol" label="协议" width="90">
          <template #default="{ row }">
            <el-tag>{{ row.protocol.toUpperCase() }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="address" label="地址" width="150" />
        <el-table-column prop="port" label="端口" width="80" />
        <el-table-column prop="transport" label="传输" width="80" />
        <el-table-column label="安全" width="70">
          <template #default="{ row }">
            <el-tag :type="row.streamSecurity !== 'none' ? 'success' : 'info'" size="small">
              {{ row.streamSecurity || '无' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="enable" label="状态" width="70">
          <template #default="{ row }">
            <el-switch v-model="row.enable" @change="toggleNode(row)" />
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" width="150" />
        <el-table-column label="操作" width="150">
          <template #default="{ row }">
            <el-button size="small" @click="showEditDialog(row)">编辑</el-button>
            <el-button size="small" type="danger" @click="deleteNode(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="isEdit ? '编辑节点' : '添加节点'" width="750px" top="5vh">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="120px">
        <el-collapse>
          <el-collapse-item title="基本信息" name="1">
            <el-form-item label="节点名称" prop="name">
              <el-input v-model="form.name" placeholder="节点显示名称" />
            </el-form-item>
            <el-form-item label="服务器" prop="serverId">
              <el-select v-model="form.serverId" placeholder="选择服务器" style="width: 100%">
                <el-option v-for="s in serverList" :key="s.id" :label="s.name" :value="s.id" />
              </el-select>
            </el-form-item>
             <el-form-item label="协议" prop="protocol">
              <el-select v-model="form.protocol" style="width: 100%">
                <el-option label="VMess" value="vmess" />
                <el-option label="VLESS" value="vless" />
                <el-option label="Shadowsocks" value="shadowsocks" />
                <el-option label="Shadowsocks 2022" value="shadowsocks2022" />
                <el-option label="Trojan" value="trojan" />
                <el-option label="Hysteria" value="hysteria" />
              </el-select>
            </el-form-item>
            <el-form-item label="地址" prop="address">
              <el-input v-model="form.address" placeholder="默认使用服务器地址" />
            </el-form-item>
            <el-form-item label="端口" prop="port">
              <el-input-number v-model="form.port" :min="1" :max="65535" style="width: 100%" />
            </el-form-item>
            <el-form-item label="绑定地址">
              <el-input v-model="form.listen" placeholder="留空则监听所有地址 (0.0.0.0)" />
            </el-form-item>
            <el-form-item label="备注">
              <el-input v-model="form.remark" type="textarea" :rows="2" placeholder="节点备注信息" />
            </el-form-item>
            <el-form-item label="前置节点">
              <div style="display: flex; gap: 12px; width: 100%; flex-wrap: wrap">
                <el-radio-group v-model="form.parentNodeType" style="flex-shrink: 0">
                  <el-radio value="">无</el-radio>
                  <el-radio value="node">其他节点</el-radio>
                  <el-radio value="group" v-if="hasMiddleNodeGroup">中间节点</el-radio>
                </el-radio-group>
                <el-select v-model="form.parentId" placeholder="选择前置节点" style="flex: 1; min-width: 200px" :disabled="form.parentNodeType !== 'node'">
                  <el-option label="无" :value="0" />
                  <el-option v-for="n in availableParentNodes" :key="n.id" :label="n.name" :value="n.id" />
                </el-select>
              </div>
            </el-form-item>
          </el-collapse-item>

          <el-collapse-item :title="'传输层设置 (' + (form.transport || 'tcp').toUpperCase() + ')'" name="2">
            <el-form-item label="传输方式" prop="transport">
              <el-select v-model="form.transport" style="width: 100%">
                <!-- Hysteria 是独立协议而非传输层，仅 hysteria 协议可选，其余协议互斥 -->
                <el-option label="TCP" value="tcp" v-if="form.protocol !== 'hysteria'" />
                <el-option label="WebSocket" value="ws" v-if="form.protocol !== 'hysteria'" />
                <el-option label="mkcp" value="mkcp" v-if="form.protocol !== 'hysteria'" />
                <el-option label="gRPC" value="grpc" v-if="form.protocol !== 'hysteria'" />
                <el-option label="HTTPUpgrade" value="httpupgrade" v-if="form.protocol !== 'hysteria'" />
                <el-option label="SplitHTTP" value="splithttp" v-if="form.protocol !== 'hysteria'" />
                <el-option label="Hysteria" value="hysteria" v-if="form.protocol === 'hysteria'" />
              </el-select>
            </el-form-item>

            <template v-if="form.transport === 'tcp'">
              <el-form-item label="Header 类型">
                <el-select v-model="form.headerType" placeholder="默认 none" style="width: 100%">
                  <el-option label="None" value="" />
                  <el-option label="HTTP" value="http" />
                </el-select>
              </el-form-item>
              <el-form-item label="Host" v-if="form.headerType === 'http'">
                <el-input v-model="form.host" placeholder="HTTP 伪装的 Host" />
              </el-form-item>
            </template>

            <template v-if="form.transport === 'ws'">
              <el-form-item label="WS 路径">
                <el-input v-model="form.path" placeholder="/ws" />
              </el-form-item>
              <el-form-item label="Host">
                <el-input v-model="form.host" placeholder="WebSocket Host header" />
              </el-form-item>
            </template>

            <template v-if="form.transport === 'mkcp'">
              <el-form-item label="MTU">
                <el-input-number v-model="form.kcpMtu" :min="576" :max="1460" />
              </el-form-item>
              <el-form-item label="TTI (ms)">
                <el-input-number v-model="form.kcpTti" :min="10" :max="100" />
              </el-form-item>
              <el-form-item label="Uplink Capacity (MBps)">
                <el-input-number v-model="form.kcpUplinkCapacity" :min="1" :max="100" />
              </el-form-item>
              <el-form-item label="Downlink Capacity (MBps)">
                <el-input-number v-model="form.kcpDownlinkCapacity" :min="1" :max="100" />
              </el-form-item>
            </template>

            <template v-if="form.transport === 'grpc'">
              <el-form-item label="Service Name">
                <el-input v-model="form.serviceName" placeholder="gRPC 服务名称" />
              </el-form-item>
              <el-form-item label="Multi Mode">
                <el-switch v-model="form.grpcMultiMode" />
              </el-form-item>
            </template>

            <template v-if="form.transport === 'httpupgrade'">
              <el-form-item label="Host">
                <el-input v-model="form.httpUpHost" placeholder="Host header" />
              </el-form-item>
              <el-form-item label="路径">
                <el-input v-model="form.httpUpPath" placeholder="/path" />
              </el-form-item>
            </template>

            <template v-if="form.transport === 'splithttp'">
              <el-form-item label="Host">
                <el-input v-model="form.host" placeholder="Host header" />
              </el-form-item>
              <el-form-item label="路径">
                <el-input v-model="form.path" placeholder="/path" />
              </el-form-item>
              <el-form-item label="Mode">
                <el-select v-model="form.splitHTTPMode" placeholder="默认 auto" clearable style="width: 100%">
                  <el-option label="auto" value="auto" />
                  <el-option label="packet-up" value="packet-up" />
                  <el-option label="stream-up" value="stream-up" />
                </el-select>
              </el-form-item>
              <el-form-item label="Headers">
                <el-input v-model="form.splitHTTPHeaders" placeholder="键:值, 键:值 (逗号分隔)" />
              </el-form-item>
            </template>

            <template v-if="form.transport === 'hysteria'">
              <el-form-item label="Version">
                <el-input-number v-model="form.hysteriaVersion" :min="1" :max="2" />
              </el-form-item>
              <el-form-item label="UDP Idle Timeout (秒)">
                <el-input-number v-model="form.hysteriaUdpIdleTimeout" :min="10" :max="300" />
              </el-form-item>
            </template>
          </el-collapse-item>

          <el-collapse-item :title="'TLS / 加密设置 (' + (form.streamSecurity || 'none') + ')'" name="3">
            <el-form-item label="流加密类型">
              <el-select v-model="form.streamSecurity" style="width: 100%">
                <el-option label="无" value="none" v-if="form.protocol !== 'trojan' && form.protocol !== 'hysteria'" />
                <el-option label="TLS" value="tls" v-if="form.protocol !== 'shadowsocks' && form.protocol !== 'shadowsocks2022'" />
                <el-option label="REALITY" value="reality" v-if="form.protocol === 'vless'" />
              </el-select>
            </el-form-item>

            <template v-if="form.streamSecurity === 'tls'">
              <el-form-item label="Fingerprint">
                <el-select v-model="form.fingerprint" placeholder="默认 chrome" style="width: 100%">
                  <el-option label="Chrome" value="chrome" />
                  <el-option label="Firefox" value="firefox" />
                  <el-option label="Safari" value="safari" />
                  <el-option label="iOS" value="ios" />
                  <el-option label="Android" value="android" />
                  <el-option label="Edge" value="edge" />
                  <el-option label="QQ" value="qq" />
                </el-select>
              </el-form-item>
              <el-form-item label="ALPN">
                <el-select v-model="form.alpn" multiple style="width: 100%">
                  <el-option label="h2" value="h2" />
                  <el-option label="http/1.1" value="http/1.1" />
                </el-select>
              </el-form-item>
              <el-form-item label="Allow Insecure">
                <el-switch v-model="form.allowInsecure" />
              </el-form-item>
              <el-form-item label="证书路径">
                <el-input v-model="form.certPath" placeholder="/etc/xray/server.crt (Backend服务器上的路径)">
                  <template #append>
                    <el-button @click="pickFile('certPath')">上传证书</el-button>
                  </template>
                </el-input>
              </el-form-item>
              <el-form-item label="私钥路径">
                <el-input v-model="form.keyPath" placeholder="/etc/xray/server.key (Backend服务器上的路径)">
                  <template #append>
                    <el-button @click="pickFile('keyPath')">上传私钥</el-button>
                  </template>
                </el-input>
              </el-form-item>
            </template>

            <template v-if="form.streamSecurity === 'reality'">
              <el-form-item label="Server Names">
                <el-input v-model="form.realityServerNames" placeholder="逗号分隔的服务名 (如 www.cloudflare.com,www.example.com)" />
              </el-form-item>
              <el-form-item label="Dest">
                <el-input v-model="form.realityDest" placeholder="目标地址:端口 (如 google.com:443)" />
              </el-form-item>
              <el-form-item label="Xver">
                <el-input-number v-model="form.realityXver" :min="0" :max="3" />
              </el-form-item>
              <el-form-item label="Short ID">
                <el-input v-model="form.realityShortId" placeholder="点击右侧按钮随机生成">
                  <template #append>
                    <el-button @click="randomizeShortId">随机生成</el-button>
                  </template>
                </el-input>
              </el-form-item>
              <el-form-item label="SpiderX">
                <el-input v-model="form.realitySpiderX" placeholder="SpiderX 路径 (如 /)" />
              </el-form-item>
              <el-form-item label="Private Key">
                <el-input v-model="form.realityPrivateKey" placeholder="Private Key (点击「随机生成」自动创建)">
                  <template #append>
                    <el-button @click="generateRealityKeys">随机生成</el-button>
                  </template>
                </el-input>
              </el-form-item>
              <el-form-item label="Public Key">
                <el-input v-model="form.realityPublicKey" placeholder="Public Key" />
              </el-form-item>
            </template>
          </el-collapse-item>

          <el-collapse-item title="Sniffing 设置" name="5">
            <el-form-item label="Enabled">
              <el-switch v-model="form.sniffingEnabled" />
            </el-form-item>
            <el-form-item label="Route Only">
              <el-switch v-model="form.sniffingRouteOnly" />
            </el-form-item>
            <el-form-item label="Dest Override">
              <el-select v-model="form.sniffingDestOverride" multiple style="width: 100%">
                <el-option label="http" value="http" />
                <el-option label="tls" value="tls" />
                <el-option label="fakedns" value="fakedns" />
                <el-option label="dns" value="dns" />
              </el-select>
            </el-form-item>
          </el-collapse-item>

          <el-collapse-item :title="'协议特定参数 (' + form.protocol.toUpperCase() + ')'" name="4">
            <el-form-item label="User Level">
              <el-input-number v-model="form.userLevel" :min="0" :max="255" />
            </el-form-item>

            <template v-if="form.protocol === 'vless'">
              <el-form-item label="Flow">
                <el-select v-model="form.flow" placeholder="选择 Flow (留空则不启用)" clearable style="width: 100%">
                  <el-option label="xtls-rprx-vision" value="xtls-rprx-vision" />
                  <el-option label="none" value="" />
                </el-select>
              </el-form-item>
            </template>

            <template v-if="form.protocol === 'shadowsocks'">
              <el-form-item label="加密方式">
                <el-select v-model="form.method" style="width: 100%">
                  <el-option label="AES-256-GCM" value="aes-256-gcm" />
                  <el-option label="AES-128-GCM" value="aes-128-gcm" />
                  <el-option label="ChaCha20-IETF-Poly1305" value="chacha20-ietf-poly1305" />
                  <el-option label="XChaCha20-IETF-Poly1305" value="xchacha20-ietf-poly1305" />
                  <el-option label="None" value="none" />
                </el-select>
              </el-form-item>
            </template>
            <template v-if="form.protocol === 'shadowsocks2022'">
              <el-form-item label="加密方式">
                <el-select v-model="form.method" style="width: 100%">
                  <el-option label="2022-blake3-aes-256-gcm" value="2022-blake3-aes-256-gcm" />
                  <el-option label="2022-blake3-aes-128-gcm" value="2022-blake3-aes-128-gcm" />
                  <el-option label="2022-blake3-chacha20-poly1305" value="2022-blake3-chacha20-poly1305" />
                </el-select>
              </el-form-item>
            </template>
            <template v-if="form.protocol === 'trojan'">
              <el-form-item label="备注">
                <el-input v-model="form.remark" type="textarea" :rows="2" placeholder="Trojan 协议节点备注" />
              </el-form-item>
            </template>

            <template v-if="form.protocol === 'vmess'">
              <el-form-item label="Alter ID">
                <el-input-number v-model="form.alterId" :min="0" :max="65535" />
              </el-form-item>
            </template>
          </el-collapse-item>
        </el-collapse>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitForm" :loading="submitting">确定</el-button>
      </template>
      <input ref="fileInput" type="file" style="display: none" @change="onFilePicked" />
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted, watch, computed } from 'vue'
import { nodeAPI, serverAPI, certAPI } from '@/api'
import request from '@/api/request'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'

const nodes = ref<any[]>([])
const serverList = ref<any[]>([])
const nodeList = ref<any[]>([])
const hasMiddleNodeGroup = ref(false)

const availableParentNodes = computed(() => {
  return nodeList.value.filter((n: any) => n.id !== editingId.value)
})

const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(0)
const submitting = ref(false)
const fileInput = ref<HTMLInputElement>()
const currentUploadField = ref<'certPath' | 'keyPath'>('certPath')

const form = reactive({
  name: '',
  serverId: undefined as number | undefined,
  protocol: 'vmess',
  address: '',
  port: 10086,
  listen: '',
  remark: '',
  enable: true,
  alterId: 0,
  transport: 'tcp',
  path: '',
  host: '',
  serviceName: '',
  headerType: '',
  grpcMultiMode: false,
  httpUpHost: '',
  httpUpPath: '',
  wsHeartbeatPeriod: 0,
  kcpMtu: 1350,
  kcpTti: 50,
  kcpUplinkCapacity: 5,
  kcpDownlinkCapacity: 20,
  // Hysteria 传输参数
  hysteriaVersion: 2,
  hysteriaUdpIdleTimeout: 60,
  // SplitHTTP 传输参数
  splitHTTPMode: '',
  splitHTTPHeaders: '',
  streamSecurity: 'none',
  fingerprint: 'chrome',
  alpn: ['h2', 'http/1.1'] as string[],
  allowInsecure: false,
  realityDest: '',
  realityXver: 0,
  realityShortId: '',
  realitySpiderX: '',
  realityPrivateKey: '',
  realityPublicKey: '',
  realityServerNames: '',
  certPath: '',
  keyPath: '',
  sniffingEnabled: true,
  sniffingDestOverride: ['http', 'tls'] as string[],
  sniffingRouteOnly: true,
  method: 'aes-256-gcm',
  userLevel: 0,
  flow: '',
  parentNodeType: '',
  parentId: 0,
})

const rules = reactive<FormRules>({
  name: [{ required: true, message: '请输入节点名称', trigger: 'blur' }],
  serverId: [{ required: true, message: '请选择服务器', trigger: 'change' }],
  protocol: [{ required: true, message: '请选择协议', trigger: 'change' }],
  port: [{ required: true, message: '请输入端口', trigger: 'blur' }],
})

const formRef = ref<FormInstance>()

watch(
  () => form.protocol,
  (proto) => {
    // 互斥：Hysteria 传输仅 hysteria 协议支持，切到其它协议时清理残留的 hysteria 传输
    if (proto !== 'hysteria' && form.transport === 'hysteria') {
      form.transport = 'tcp'
    }
    if (proto === 'vmess' && form.streamSecurity === 'reality') {
      form.streamSecurity = 'tls'
    } else if (proto === 'shadowsocks' || proto === 'shadowsocks2022') {
      form.streamSecurity = 'none'
    } else if (proto === 'hysteria') {
      // Hysteria 基于 QUIC/TLS，强制使用 TLS，证书在「TLS / 加密设置」中统一配置
      form.streamSecurity = 'tls'
      form.transport = 'hysteria'
    } else if (proto === 'trojan') {
      form.streamSecurity = 'tls'
    }
    // vless 仅在有 TLS/REALITY 外层时才带 flow，无加密时 Flow 必须为空
    if (proto === 'vless' && form.streamSecurity !== 'none') {
      form.flow = 'xtls-rprx-vision'
    } else {
      form.flow = ''
    }
    // 根据协议设置默认加密方式
    if (proto === 'shadowsocks') {
      form.method = 'aes-256-gcm'
    } else if (proto === 'shadowsocks2022') {
      form.method = '2022-blake3-aes-256-gcm'
    }
  }
)

// 流加密类型切到「无」时，同步清空 Flow（xtls-rprx-vision 必须有 TLS/REALITY 外层）
watch(
  () => form.streamSecurity,
  (sec) => {
    if (sec === 'none') {
      form.flow = ''
    }
  }
)

onMounted(async () => {
  await Promise.all([loadNodes(), loadServers(), loadNodesForParent(), checkMiddleNodeGroup()])
})

async function loadNodesForParent() {
  try {
    nodeList.value = await nodeAPI.list()
  } catch (error) {
    console.error(error)
  }
}

async function checkMiddleNodeGroup() {
  try {
    const res: any = await request.get('/subscription/template-check')
    hasMiddleNodeGroup.value = !!res.hasMiddleNodeGroup
  } catch {
    hasMiddleNodeGroup.value = false
  }
}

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

function resetForm() {
  Object.assign(form, {
    name: '',
    serverId: undefined,
    protocol: 'vmess',
    address: '',
    port: 10086,
    listen: '',
    remark: '',
    enable: true,
    alterId: 0,
    transport: 'tcp',
    path: '',
    host: '',
    serviceName: '',
    headerType: '',
    grpcMultiMode: false,
    httpUpHost: '',
    httpUpPath: '',
    wsHeartbeatPeriod: 0,
    kcpMtu: 1350,
    kcpTti: 50,
    kcpUplinkCapacity: 5,
    kcpDownlinkCapacity: 20,
    hysteriaVersion: 2,
    hysteriaUdpIdleTimeout: 60,
    splitHTTPMode: '',
    splitHTTPHeaders: '',
    streamSecurity: 'none',
    fingerprint: 'chrome',
    alpn: ['h2', 'http/1.1'],
    allowInsecure: false,
    certPath: '',
    keyPath: '',
    realityDest: '',
    realityXver: 0,
    realityShortId: '',
    realitySpiderX: '',
    realityPrivateKey: '',
    realityPublicKey: '',
    realityServerNames: '',
    sniffingEnabled: true,
    sniffingDestOverride: ['http', 'tls'],
    sniffingRouteOnly: true,
    method: 'aes-256-gcm',
    userLevel: 0,
    flow: '',
    parentNodeType: '',
    parentId: 0,
  })
}

function showAddDialog() {
  isEdit.value = false
  resetForm()
  dialogVisible.value = true
}

function showEditDialog(row: any) {
  isEdit.value = true
  editingId.value = row.id

  const sec = row.streamSecurity || 'none'

  Object.assign(form, {
    name: row.name || '',
    serverId: row.serverId,
    protocol: row.protocol || 'vmess',
    address: row.address || '',
    port: row.port || 10086,
    listen: row.listen || '',
    remark: row.remark || '',
    enable: row.enable !== undefined ? row.enable : true,
    alterId: row.alterId || 0,
    transport: row.transport || 'tcp',
    path: row.path || '',
    host: row.host || '',
    serviceName: row.serviceName || '',
    headerType: row.headerType || '',
    grpcMultiMode: !!row.grpcMultiMode,
    httpUpHost: row.httpUpHost || '',
    httpUpPath: row.httpUpPath || '',
    wsHeartbeatPeriod: row.wsHeartbeatPeriod || 0,
    kcpMtu: row.kcpMtu || 1350,
    kcpTti: row.kcpTti || 50,
    kcpUplinkCapacity: row.kcpUplinkCapacity || 5,
    kcpDownlinkCapacity: row.kcpDownlinkCapacity || 20,
    hysteriaVersion: row.hysteriaVersion || 2,
    hysteriaUdpIdleTimeout: row.hysteriaUdpIdleTimeout || 60,
    splitHTTPMode: row.splitHTTPMode || '',
    splitHTTPHeaders: row.splitHTTPHeaders || '',
    streamSecurity: sec,
    fingerprint: row.fingerprint || 'chrome',
    alpn: row.alpn ? (Array.isArray(row.alpn) ? row.alpn : row.alpn.split(',').map((s: string) => s.trim())) : ['h2', 'http/1.1'],
    allowInsecure: !!row.allowInsecure,
    realityDest: row.realityDest || '',
    realityXver: row.realityXver || 0,
    realityShortId: row.realityShortId || '',
    realitySpiderX: row.realitySpiderX || '',
    realityPrivateKey: row.realityPrivateKey || '',
    realityPublicKey: row.realityPublicKey || '',
    realityServerNames: row.realityServerNames || '',
    certPath: row.certPath || '',
    keyPath: row.keyPath || '',
    sniffingEnabled: row.sniffingEnabled !== false,
    sniffingDestOverride: row.sniffingDestOverride
      ? (Array.isArray(row.sniffingDestOverride)
          ? row.sniffingDestOverride
          : row.sniffingDestOverride.split(',').map((s: string) => s.trim()))
      : ['http', 'tls'],
    sniffingRouteOnly: row.sniffingRouteOnly !== false,
    method: row.method || (row.protocol === 'shadowsocks2022' ? '2022-blake3-aes-256-gcm' : 'aes-256-gcm'),
    userLevel: row.userLevel || 0,
    flow: row.flow || '',
    parentNodeType: row.parentNodeType || '',
    parentId: row.parentId || 0,
  })
  dialogVisible.value = true
}

function prepareSubmitData(): any {
  const data: any = {
    name: form.name,
    serverId: form.serverId,
    protocol: form.protocol,
    address: form.address,
    port: form.port,
    listen: form.listen,
    remark: form.remark,
    alterId: form.alterId,
    transport: form.transport,
    path: form.path,
    host: form.host,
    serviceName: form.serviceName,
    headerType: form.headerType,
    grpcMultiMode: form.grpcMultiMode,
    httpUpHost: form.httpUpHost,
    httpUpPath: form.httpUpPath,
    wsHeartbeatPeriod: form.wsHeartbeatPeriod,
    kcpMtu: form.kcpMtu,
    kcpTti: form.kcpTti,
    kcpUplinkCapacity: form.kcpUplinkCapacity,
    kcpDownlinkCapacity: form.kcpDownlinkCapacity,
    hysteriaVersion: form.hysteriaVersion,
    hysteriaUdpIdleTimeout: form.hysteriaUdpIdleTimeout,
    splitHTTPMode: form.splitHTTPMode,
    splitHTTPHeaders: form.splitHTTPHeaders,
    streamSecurity: form.streamSecurity,
    fingerprint: form.fingerprint,
    alpn: Array.isArray(form.alpn) ? form.alpn.join(',') : form.alpn,
    allowInsecure: form.allowInsecure,
    realityDest: form.realityDest,
    realityXver: form.realityXver,
    realityShortId: form.realityShortId,
    realitySpiderX: form.realitySpiderX,
    realityPrivateKey: form.realityPrivateKey,
    realityPublicKey: form.realityPublicKey,
    realityServerNames: form.realityServerNames,
    certPath: form.certPath,
    keyPath: form.keyPath,
    sniffingEnabled: form.sniffingEnabled,
    sniffingDestOverride: Array.isArray(form.sniffingDestOverride)
      ? form.sniffingDestOverride.join(',')
      : form.sniffingDestOverride,
    sniffingRouteOnly: form.sniffingRouteOnly,
    method: form.method,
    userLevel: form.userLevel,
    flow: form.flow,
    parentNodeType: form.parentNodeType,
    parentId: form.parentNodeType === 'node' ? form.parentId : 0,
  }
  return data
}

async function submitForm() {
  if (!formRef.value) return
  await formRef.value.validate(async (valid: boolean) => {
    if (valid) {
      submitting.value = true
      try {
        const data = prepareSubmitData()
        if (isEdit.value) {
          await nodeAPI.update(editingId.value, data)
          ElMessage.success('节点更新成功')
        } else {
          await nodeAPI.create(data)
          ElMessage.success('节点添加成功')
        }
        dialogVisible.value = false
        loadNodes()
      } catch (error: any) {
        const msg = error?.response?.data?.error || error?.message || '操作失败'
        ElMessage.error(`保存失败: ${msg}`)
      } finally {
        submitting.value = false
      }
    }
  })
}

function randomizeShortId() {
  const bytes = new Uint8Array(8)
  crypto.getRandomValues(bytes)
  form.realityShortId = Array.from(bytes).map(b => b.toString(16).padStart(2, '0')).join('')
}

async function generateRealityKeys() {
  try {
    const res: any = await nodeAPI.generateRealityKeys()
    form.realityPrivateKey = res.privateKey
    form.realityPublicKey = res.publicKey
    ElMessage.success('密钥对已生成')
  } catch (error) {
    console.error(error)
  }
}

// 触发隐藏的文件选择框，记录当前要回填的字段（证书/私钥）
function pickFile(field: 'certPath' | 'keyPath') {
  currentUploadField.value = field
  fileInput.value?.click()
}

// 选择文件后上传到 backend/ssl，并将返回路径自动填入对应输入框
async function onFilePicked(e: Event) {
  const target = e.target as HTMLInputElement
  const file = target.files?.[0]
  if (!file) return
  const field = currentUploadField.value
  const api = field === 'certPath' ? certAPI.uploadCert : certAPI.uploadKey
  try {
    const res: any = await api(file)
    form[field] = res.path
    // 域名由后端从证书（certPath）自动解析，前端不再展示 SNI 输入框
    const domainTip = field === 'certPath' && res.domain ? `（证书域名：${res.domain}）` : ''
    ElMessage.success('文件已上传，路径已自动填入' + domainTip)
  } catch (error: any) {
    const msg = error?.response?.data?.error || error?.message || '上传失败'
    ElMessage.error(`上传失败: ${msg}`)
  } finally {
    target.value = ''
  }
}

async function toggleNode(row: any) {
  try {
    await nodeAPI.toggle(row.id)
    ElMessage.success('节点状态已更新')
  } catch (error) {
    console.error(error)
  }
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

.el-collapse-item__content {
  padding-bottom: 10px;
}
</style>
