"""Generate private browser-service credentials; never print the token."""
from pathlib import Path
import secrets
import os

p=Path(__file__).resolve().with_name('.browser.env')
if p.exists():
    raise SystemExit('.browser.env already exists; kept the existing credentials.')
with p.open('x',encoding='utf-8') as f:
    f.write('STORE_BROWSER_TOKEN='+secrets.token_urlsafe(36)+'\n')
    f.write('STORE_BROWSER_PROXY=http://mihomo:7890\n')
os.chmod(p,0o600)
print('Created private .browser.env. Open it locally to enter STORE_BROWSER_TOKEN into the library; do not share it.')
