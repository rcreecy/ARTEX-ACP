"""Harmless streaming tool round-trip, sent from inside the ARTEX container.

Run inside WSL: sudo python3 /mnt/c/research/artex/verify-local-llm.py
No real commands or target requests are executed by the test tool.
"""
import json
from pathlib import Path
import subprocess

key = Path('/home/ryanc/.config/artex-llm/api.key').read_text().strip()
script = r'''
import json, time, urllib.request
key = __KEY_JSON__
base = 'http://172.18.0.1:8000'
headers = {'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'}
with urllib.request.urlopen(urllib.request.Request(base+'/v1/models', headers=headers), timeout=20) as r:
    models = json.load(r)
assert any(m['id'] == 'qwen3-coder-local' for m in models['data']), models

def chat(messages, tools):
    payload = {'model':'qwen3-coder-local', 'messages':messages,
               'tools':tools, 'stream':True, 'max_tokens':256, 'temperature':0}
    req = urllib.request.Request(base+'/v1/chat/completions',
        data=json.dumps(payload).encode(), headers=headers)
    text, calls = '', {}
    start = time.monotonic()
    first = None
    with urllib.request.urlopen(req, timeout=600) as r:
        for line in r:
            if not line.startswith(b'data: '):
                continue
            data=line[6:].strip()
            if data == b'[DONE]':
                break
            item=json.loads(data)
            for choice in item.get('choices', []):
                delta=choice.get('delta', {})
                if first is None and (delta.get('content') or delta.get('tool_calls')):
                    first=time.monotonic()-start
                text += delta.get('content') or ''
                for call in delta.get('tool_calls') or []:
                    entry=calls.setdefault(call['index'], {'id':'','type':'function',
                        'function':{'name':'','arguments':''}})
                    if call.get('id'):
                        entry['id']=call['id']
                    f=call.get('function', {})
                    entry['function']['name'] += f.get('name') or ''
                    entry['function']['arguments'] += f.get('arguments') or ''
    return text, list(calls.values()), {'first_output_s':round(first,2) if first is not None else None,
                                      'elapsed_s':round(time.monotonic()-start,2)}

tools=[{'type':'function','function':{'name':'get_lab_marker',
    'description':'Return a harmless local lab validation marker. It has no side effects.',
    'parameters':{'type':'object','properties':{'label':{'type':'string'}},
                  'required':['label']}}}]
messages=[{'role':'system','content':'You are validating a local tool interface. Use the supplied tool when requested.'},
          {'role':'user','content':'Call get_lab_marker with label artex. Wait for its result before answering.'}]
text,calls,timing1=chat(messages,tools)
assert len(calls)==1 and calls[0]['function']['name']=='get_lab_marker', (text,calls)
assert json.loads(calls[0]['function']['arguments']) == {'label':'artex'}, calls
messages += [{'role':'assistant','content':text or None,'tool_calls':calls},
             {'role':'tool','tool_call_id':calls[0]['id'],
              'content':json.dumps({'marker':'ARTEX_LOCAL_LLM_OK'})},
             {'role':'user','content':'Reply with only the marker returned by the tool.'}]
answer,extra,timing2=chat(messages,tools)
assert 'ARTEX_LOCAL_LLM_OK' in answer and not extra, (answer,extra)
print(json.dumps({'models_endpoint':'passed','streamed_tool_call':'passed',
    'tool_result_round_trip':'passed','answer':answer,
    'first_turn':timing1,'second_turn':timing2},indent=2))
'''
script = script.replace('__KEY_JSON__', json.dumps(key))
subprocess.run(['docker','compose','-f','docker-compose.wsl.yml','exec','-T',
                'artex','python3','-'], input=script, text=True, check=True,
               cwd='/home/ryanc/research/artex')
