"""Generate a local worker key without overwriting an existing configuration."""
from pathlib import Path
import os
import secrets

root=Path(__file__).resolve().parent
target=root/'.env'
try:
    fd=os.open(target,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
except FileExistsError:
    print('Existing .env preserved.')
else:
    with os.fdopen(fd,'w',encoding='utf-8') as f:
        f.write('SOURCE_WORKER_TOKEN='+secrets.token_urlsafe(36)+'\n')
    print('Created .env. Use its SOURCE_WORKER_TOKEN value in the library connection form.')
