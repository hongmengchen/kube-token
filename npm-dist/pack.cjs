// Package only the six verified release executables; no source or credentials.
const fs=require('node:fs'),path=require('node:path'),os=require('node:os'),crypto=require('node:crypto')
const {execFileSync}=require('node:child_process')
const [repo,command,version,input,output]=process.argv.slice(2)
if(!/^(harness-terminal|argo-token|kube-token|npm-token)$/.test(repo)||
   command!==(repo==='harness-terminal'?'hmck':repo)||!/^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(version))throw Error('Invalid package identity or version')
const sums=new Map(fs.readFileSync(path.join(input,'checksums.txt'),'utf8').split(/\r?\n/).filter(Boolean).map(line=>{
  const m=/^([a-f0-9]{64})\s+\*?([^/\\]+)$/.exec(line);if(!m)throw Error('Invalid checksums');return [m[2],m[1]]
}))
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'ht-npm-pack-'))
try{
  fs.mkdirSync(path.join(dir,'bin'))
  for(const platform of ['darwin_amd64','darwin_arm64','linux_amd64','linux_arm64','windows_amd64','windows_arm64']){
    const name=command+'_'+platform+(platform.startsWith('windows')?'.exe':'')
    const data=fs.readFileSync(path.join(input,name))
    if(!sums.has(name)||crypto.createHash('sha256').update(data).digest('hex')!==sums.get(name))throw Error('Checksum mismatch: '+name)
    fs.writeFileSync(path.join(dir,'bin',name),data,{mode:0o755})
  }
  fs.copyFileSync(path.join(__dirname,'run.cjs'),path.join(dir,'run.cjs'))
  fs.writeFileSync(path.join(dir,'package.json'),JSON.stringify({name:'@hongmengchen/'+repo,version,description:'Native '+repo+' command',license:'MIT',repository:{type:'git',url:'git+https://github.com/hongmengchen/'+repo+'.git'},bin:{[command]:'run.cjs'},files:['run.cjs','bin'],engines:{node:'>=18'}},null,2))
  fs.mkdirSync(output,{recursive:true})
  const args=['pack',dir,'--ignore-scripts','--pack-destination',path.resolve(output)]
  if(process.platform==='win32')execFileSync(process.execPath,[path.join(path.dirname(process.execPath),'node_modules/npm/bin/npm-cli.js'),...args],{stdio:'inherit'})
  else execFileSync('npm',args,{stdio:'inherit'})
}finally{fs.rmSync(dir,{recursive:true,force:true})}
