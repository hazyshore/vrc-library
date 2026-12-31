"""检查通用飞牛包的向导，不依赖 NAS。"""
import json
import unittest

from build_fpk import ROOT, test_package_file as make_test_file


class PackageLanguagesTest(unittest.TestCase):
    def test_universal_package(self):
        for name in ('manifest', 'ui/config', 'wizard/install', 'wizard/config', 'wizard/upgrade'):
            raw = (ROOT / 'fnos' / name).read_bytes()
            for test in (False, True):
                with self.subTest(file=name, test=test):
                    content = make_test_file(name, raw) if test else raw
                    self.assertNotIn(b'${', content)
                    if not name.startswith('wizard/'):
                        continue
                    steps = json.loads(content)
                    for step in steps:
                        tips = next(item for item in step['items'] if item['type'] == 'tips')
                        chinese, english, japanese = tips['helpText'].splitlines()
                        self.assertRegex(chinese, '[一-龥]')
                        self.assertRegex(english, '[a-zA-Z]')
                        self.assertRegex(japanese, '[ぁ-んァ-ン]')
                    fields = {item['field']: item for step in steps for item in step['items'] if 'field' in item}
                    self.assertEqual(set(fields), {'wizard_admin_user', 'wizard_admin_password', 'wizard_listen_ipv6'})
                    ipv6 = fields['wizard_listen_ipv6']
                    self.assertEqual(ipv6['initValue'], 'off')
                    self.assertEqual([option['value'] for option in ipv6['options']], ['off', 'on'])


if __name__ == '__main__':
    unittest.main()
