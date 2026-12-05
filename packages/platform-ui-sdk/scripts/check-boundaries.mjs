import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath} from 'node:url';
import ts from 'typescript';
const root=fileURLToPath(new URL('../src/',import.meta.url));
let errors=0;
function walk(dir){for(const entry of fs.readdirSync(dir,{withFileTypes:true})){
 const file=path.join(dir,entry.name);if(entry.isDirectory()){walk(file);continue;}
 if(!/\.tsx?$/.test(file) || /\.test\./.test(file))continue;
 const source=ts.createSourceFile(file,fs.readFileSync(file,'utf8'),ts.ScriptTarget.Latest,true);
 function check(module){
  const name=module.text;
  if(name.startsWith('.') ? !path.resolve(path.dirname(file),name).startsWith(root) : name!=='react' && name!=='react/jsx-runtime'){
   console.error(`${path.relative(root,file)}: forbidden SDK dependency ${name}`);errors++;
  }
 }
 function visit(node){
  if((ts.isImportDeclaration(node)||ts.isExportDeclaration(node)) && node.moduleSpecifier)check(node.moduleSpecifier);
  if(ts.isCallExpression(node) && (node.expression.kind===ts.SyntaxKind.ImportKeyword || node.expression.getText(source)==='require')){
   if(node.arguments.length!==1 || !ts.isStringLiteral(node.arguments[0])){console.error('Non-static SDK import');errors++;}else check(node.arguments[0]);
  }
  ts.forEachChild(node,visit);
 }
 visit(source);
}}
walk(root);if(errors)process.exit(1);console.log('UI SDK dependency boundaries passed');
