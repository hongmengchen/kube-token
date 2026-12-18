const fs=require('node:fs'),crypto=require('node:crypto'),{execFileSync}=require('node:child_process')
const [file,version,repo]=process.argv.slice(2)
const name='@hongmengchen/'+repo
const base='https://registry.npmjs.org/'+encodeURIComponent(name)
const compare=(a,b)=>{const x=a.split('.').map(Number),y=b.split('.').map(Number);for(let i=0;i<3;i++)if(x[i]!==y[i])return x[i]-y[i];return 0}
async function main(){
  if(!/^(harness-terminal|argo-token|kube-token|npm-token)$/.test(repo)||!/^\d+\.\d+\.\d+$/.test(version)||process.env.GITHUB_REPOSITORY!=='hongmengchen/'+repo||process.env.GITHUB_REF!=='refs/heads/main')throw Error('Invalid publish context')
  const meta=JSON.parse(execFileSync('tar',['-xOf',file,'package/package.json'],{encoding:'utf8'}))
  if(meta.name!==name||meta.version!==version||meta.scripts)throw Error('Invalid package metadata')
  const expected='sha512-'+crypto.createHash('sha512').update(fs.readFileSync(file)).digest('base64')
  const response=await fetch(base,{signal:AbortSignal.timeout(20000)})
  if(!response.ok&&response.status!==404)throw Error('Registry lookup failed: '+response.status)
  const data=response.ok?await response.json():{}
  const latest=data['dist-tags']?.latest
  if(latest&&(!/^\d+\.\d+\.\d+$/.test(latest)||compare(latest,version)>0))throw Error('Refusing to move latest backwards')
  if(data.versions?.[version]){
    if(data.versions[version].dist?.integrity!==expected)throw Error('Existing version bytes differ')
    if(latest!==version)throw Error('Existing version matches but latest differs; inspect dist-tag manually')
    console.log('Version already published with matching bytes and latest tag');return
  }
  execFileSync('npm',['publish',file,'--ignore-scripts','--access','public','--tag','latest','--provenance','--registry=https://registry.npmjs.org/'],{stdio:'inherit'})
}
main().catch(e=>{console.error(e.message);process.exitCode=1})
