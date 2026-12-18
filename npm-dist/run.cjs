#!/usr/bin/env node
const path=require('node:path'),{spawnSync}=require('node:child_process')
const pkg=require('./package.json')
const command=Object.keys(pkg.bin)[0]
const arch={x64:'amd64',arm64:'arm64'}[process.arch]
if(!arch||!['darwin','linux','win32'].includes(process.platform)){
  console.error('Unsupported platform: '+process.platform+'/'+process.arch);process.exit(1)
}
const os=process.platform==='win32'?'windows':process.platform
const exe=path.join(__dirname,'bin',command+'_'+os+'_'+arch+(os==='windows'?'.exe':''))
const result=spawnSync(exe,process.argv.slice(2),{stdio:'inherit',windowsHide:false,env:{...process.env,HMCK_NPM_MANAGED_TOOL:command}})
if(result.error){console.error(result.error.message);process.exit(1)}
if(result.signal){process.kill(process.pid,result.signal)}else process.exit(result.status??1)
