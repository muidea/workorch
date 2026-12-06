"""共享 authoring mock 的本地合同测试，不连接服务。"""
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import unittest

module_spec = importlib.util.spec_from_file_location('authoring_mock', Path(__file__).with_name('verify_authoring_mock.py'))
assert module_spec is not None and module_spec.loader is not None
mock = importlib.util.module_from_spec(module_spec)
module_spec.loader.exec_module(mock)
AuthoringMockError = mock.AuthoringMockError
authoring_response = mock.authoring_response


def prompt(value, section='C3.specification-request'):
    return '### C0.specification-contract\n合同\n### ' + section + '\n' + json.dumps(value, ensure_ascii=False)


class AuthoringMockTest(unittest.TestCase):
    def candidate(self):
        return {'goal': {'CandidateItemRef': 'authoring-goal', 'Text': '目标'},
                'candidateAcceptance': [{'CandidateItemRef': 'derived-dod:user:1', 'Text': '用户约束'},
                                        {'CandidateItemRef': 'derived-dod:template:1', 'Text': '模板约束'}],
                'inputHash': 'input', 'templateHash': 'template', 'resourceSnapshotHash': 'resources',
                'expectedResources': [{'ID': 'resource', 'Ref': 'file', 'SnapshotHash': 'snapshot', 'Required': True, 'Available': True}]}

    def profile(self):
        return {'ID': 'fixture', 'EvidenceRequirements': [
            {'ID': '*', 'Scope': 'dodItem', 'RequiredEvidenceKinds': ['validation'],
             'AcceptedStepKinds': ['shell/run']}]}

    def canonical_review_fixture(self, value):
        # 仅构造 critic 输入，不能绕过 Go owner compiler 或声称正式准入。
        mapping = authoring_response(prompt(value))['mapping']
        goal = value['goal']
        spec = {'Version': 1, 'GoalItemRef': goal['CandidateItemRef'],
                'GoalTextHash': 'definition-text-sha256:' + hashlib.sha256(goal['Text'].encode()).hexdigest(),
                'Dimensions': [{'ID': 'dimension', 'Required': True, 'Activated': True, 'ResourceIDs': []}],
                'Requirements': [{'ID': 'goal', 'DimensionID': 'dimension', 'Required': True,
                                  'SourceKind': 'USER_EXPLICIT', 'SourceItemRefs': [goal['CandidateItemRef']],
                                  'ResourceIDs': [], 'Text': goal['Text']}],
                'Obligations': [], 'Verifications': [], 'Resources': copy.deepcopy(value['expectedResources']), 'Reviews': []}
        for index, item in enumerate(value['candidateAcceptance']):
            requirement, obligation = f'canonical-{index}', f'obligation-{index}'
            spec['Requirements'].append({'ID': requirement, 'DimensionID': 'dimension', 'Required': True,
                                         'SourceKind': mock._source_kind(item['CandidateItemRef']),
                                         'SourceItemRefs': [item['CandidateItemRef']], 'ResourceIDs': [], 'Text': item['Text']})
            spec['Obligations'].append({'ID': obligation, 'RequirementID': requirement,
                                        'DoDItemRefs': [item['CandidateItemRef']], 'Text': item['Text']})
            spec['Verifications'].append({'ID': f'verification-{index}', 'ObligationID': obligation,
                                          **mapping['Obligations'][index]['Verification']})
        return {**value, 'kind': 'verifier_feasibility', 'proposalHash': 'exact', 'specification': spec}

    def test_current_wire_returns_only_semantic_fields(self):
        self.assertEqual(authoring_response(prompt({'outputShape': {'AdditionalItems': []}}, 'C1.derivation-input')), {'AdditionalItems': []})
        mapping = authoring_response(prompt(self.candidate()))['mapping']
        for field in ('Protocol', 'InputHash', 'TemplateSnapshotHash', 'ResourceSnapshotHash'):
            self.assertNotIn(field, mapping)
        review_input = self.canonical_review_fixture(self.candidate())
        review = authoring_response(prompt(review_input))['review']
        self.assertNotIn('Kind', review)
        self.assertNotIn('SpecificationHash', review)

    def test_section_messages_preserve_full_independent_review(self):
        value = self.canonical_review_fixture(self.candidate())
        parts = ({key: item for key, item in value.items() if key not in ('kind', 'requiredRequirementIDs')},
                 {'kind': value['kind'], 'requiredRequirementIDs': []})
        messages = [{'role': 'developer', 'content': [{'type': 'input_text', 'text': '### C0.specification-contract\n合同'}]}]
        for section, part in zip(('C1.specification-snapshot', 'C3.specification-request'), parts):
            messages.append({'role': 'user', 'content': [{'type': 'input_text', 'text': '### ' + section + '\n' + json.dumps(part, ensure_ascii=False)}]})
        reconstructed, _ = mock.authoring_prompt_payloads(messages)
        self.assertEqual(reconstructed, {**value, 'requiredRequirementIDs': []})
        self.assertEqual(authoring_response(messages), authoring_response(prompt(reconstructed)))
        messages[-1]['content'][0]['text'] = '### C3.specification-request\n' + json.dumps({'kind': value['kind'], 'goal': {'Text': 'overwritten'}})
        with self.assertRaises(mock.AuthoringMockError):
            authoring_response(messages)

    def test_non_authoring_is_not_intercepted(self):
        self.assertIsNone(authoring_response('### C3.semantic-authority\n{}'))
        self.assertIsNone(authoring_response('### C3.derivation-input\n' + json.dumps({'outputShape': {'AdditionalItems': []}})))

    def test_derivation_does_not_return_owner_identity(self):
        self.assertEqual(authoring_response(prompt({'outputShape': {'AdditionalItems': []}}, 'C1.derivation-input')), {'AdditionalItems': []})
        with self.assertRaises(AuthoringMockError):
            authoring_response(prompt({'outputShape': {'AuthoringInputHash': 'input', 'TemplateSnapshotHash': 'template'}}, 'C1.derivation-input'))
        with self.assertRaises(AuthoringMockError):
            authoring_response('### C1.derivation-input\n{"outputShape":{"AdditionalItems":[]}}\n### C3.specification-request\n{}')

    def test_sectioned_proposal_and_revision_sections(self):
        value = self.candidate()
        value['profiles'] = [self.profile()]
        source_part = {k: value[k] for k in ('goal', 'candidateAcceptance', 'inputHash', 'templateHash', 'resourceSnapshotHash', 'expectedResources')}
        profiles_part = {'profiles': value['profiles']}
        request_part = {'wireContractRef': 'wire-ref', 'wireContractHash': 'wire-hash'}
        feedback_part = {'previous': {}, 'feedback': {}, 'feedbackHash': 'fb-hash', 'issueRefs': []}
        sections = [
            ('C0.specification-contract', '合同'),
            ('C1.specification-source', json.dumps(source_part, ensure_ascii=False)),
            ('C2.specification-profiles', json.dumps(profiles_part, ensure_ascii=False)),
            ('C3.specification-request', json.dumps(request_part, ensure_ascii=False)),
            ('C4.authoring-feedback', json.dumps(feedback_part, ensure_ascii=False)),
        ]
        partitioned = '\n'.join(f'### {name}\n{body}' for name, body in sections)
        self.assertEqual(authoring_response(partitioned), authoring_response(prompt(value)))

    def test_proposal_only_maps_sealed_sources(self):
        value = self.candidate()
        original = copy.deepcopy(value)
        response = authoring_response(prompt(value))
        self.assertEqual(value, original)
        self.assertEqual(set(response), {'mapping'})
        mapping = response['mapping']
        for field in ('Protocol', 'InputHash', 'TemplateSnapshotHash', 'ResourceSnapshotHash'):
            self.assertNotIn(field, mapping)
        refs = [item['CandidateItemRef'] for item in value['candidateAcceptance']]
        self.assertEqual([o['CandidateItemRef'] for o in mapping['Obligations']], refs)
        for field in ('GoalRequirement', 'Dimensions', 'Requirements'):
            self.assertNotIn(field, mapping)
        self.assertNotIn(value['goal']['CandidateItemRef'], refs)
        for row in mapping['Obligations']:
            self.assertEqual(set(row), {'CandidateItemRef', 'Verification'})
            verification = row['Verification']
            self.assertEqual(verification['Status'], 'UNVERIFIED')
            self.assertTrue(verification['ProfileID'] == verification['EvidenceRequirementID'] == verification['Scope'] == '')
        for field in ('Resources', 'Reviews', 'GoalTextHash', 'Version', 'SourceKind', 'Required'):
            self.assertNotIn(field, mapping)

    def test_feasibility_is_unknown_without_profile_declaration(self):
        review = self.canonical_review_fixture(self.candidate())
        self.assertEqual(authoring_response(prompt(review))['review']['Status'], 'UNKNOWN')
        for verification in review['specification']['Verifications']:
            verification['Status'] = 'DECLARED'
        self.assertEqual(authoring_response(prompt(review))['review']['Status'], 'UNKNOWN')
        review['specification']['Reviews'] = [{'Status': 'PASS'}]
        with self.assertRaises(AuthoringMockError):
            authoring_response(prompt(review))

    def test_exact_profile_binding_and_forged_declaration(self):
        value = self.candidate()
        value['profiles'] = [self.profile()]
        mapping = authoring_response(prompt(value))['mapping']
        self.assertTrue(all(o['Verification']['Status'] == 'DECLARED' and o['Verification']['ProfileID'] == 'fixture'
                            for o in mapping['Obligations']))
        review = self.canonical_review_fixture(value)
        result = authoring_response(prompt(review))['review']
        self.assertEqual(result['Status'], 'PASS')
        self.assertNotIn('SpecificationHash', result)
        self.assertEqual(result['RequirementIDs'], [r['ID'] for r in review['specification']['Requirements']])
        for field in ('ProfileID', 'EvidenceRequirementID', 'Scope', 'Status'):
            forged = copy.deepcopy(review)
            forged['specification']['Verifications'][0][field] = 'invented'
            self.assertEqual(authoring_response(prompt(forged))['review']['Status'], 'UNKNOWN')
        value['profiles'].append(copy.deepcopy(value['profiles'][0]))
        self.assertTrue(all(o['Verification']['Status'] == 'UNVERIFIED'
                            for o in authoring_response(prompt(value))['mapping']['Obligations']))
        value['profiles'] = [None]
        with self.assertRaises(AuthoringMockError):
            authoring_response(prompt(value))

    def test_full_37_candidates_and_six_independent_reviews(self):
        value = self.candidate()
        value['candidateAcceptance'] = [
            {'CandidateItemRef': f'derived-dod:{kind}:{index:06d}', 'Text': f'{kind}完整原文\n条目{index}'}
            for kind, count in (('user', 5), ('template', 13), ('generated', 19))
            for index in range(1, count + 1)]
        value['profiles'] = [self.profile()]
        mapping = authoring_response(prompt(value))['mapping']
        self.assertEqual(len(mapping['Obligations']), 37)
        review = self.canonical_review_fixture(value)
        original = copy.deepcopy(review['specification'])
        for kind in mock.KINDS:
            review['kind'] = kind
            self.assertEqual(authoring_response(prompt(review))['review']['Status'], 'PASS')
        self.assertEqual(review['specification'], original)

    def test_six_reviews_reject_omission_changed_text_and_wrong_source(self):
        value = self.candidate()
        value['profiles'] = [self.profile()]
        review = self.canonical_review_fixture(value)
        for kind in mock.KINDS:
            for defect in ('missing', 'changed', 'source', 'goal', 'hash', 'duplicate'):
                forged = copy.deepcopy(review)
                forged['kind'] = kind
                spec = forged['specification']
                if defect == 'missing':
                    spec['Obligations'].pop()
                elif defect == 'changed':
                    spec['Obligations'][0]['Text'] = '弱化后的文字'
                elif defect == 'source':
                    spec['Requirements'][1]['SourceKind'] = 'DERIVED'
                elif defect == 'goal':
                    spec['Requirements'][0]['Text'] = '改变目标'
                elif defect == 'hash':
                    spec['GoalTextHash'] = 'wrong'
                else:
                    spec['Requirements'].append(copy.deepcopy(spec['Requirements'][1]))
                with self.subTest(kind=kind, defect=defect):
                    self.assertEqual(authoring_response(prompt(forged))['review']['Status'], 'FAIL')

    def test_six_reviews_reject_invalid_canonical_node_identities(self):
        value = self.candidate()
        value['profiles'] = [self.profile()]
        review = self.canonical_review_fixture(value)
        for kind in mock.KINDS:
            for defect in ('duplicate_dimension', 'missing_dimension_id', 'missing_obligation_id',
                           'duplicate_verification_id', 'missing_verification_id'):
                forged = copy.deepcopy(review)
                forged['kind'] = kind
                spec = forged['specification']
                if defect == 'duplicate_dimension':
                    spec['Dimensions'].append(copy.deepcopy(spec['Dimensions'][0]))
                elif defect == 'missing_dimension_id':
                    spec['Dimensions'][0].pop('ID')
                elif defect == 'missing_obligation_id':
                    spec['Obligations'][0].pop('ID')
                    spec['Verifications'][0].pop('ObligationID')
                elif defect == 'duplicate_verification_id':
                    spec['Verifications'][1]['ID'] = spec['Verifications'][0]['ID']
                else:
                    spec['Verifications'][0].pop('ID')
                with self.subTest(kind=kind, defect=defect):
                    self.assertEqual(authoring_response(prompt(forged))['review']['Status'], 'FAIL')

    def test_resource_review_rejects_changed_sealed_facts(self):
        value = self.candidate()
        value['profiles'] = [self.profile()]
        review = self.canonical_review_fixture(value)
        review['kind'] = 'resource_environment'
        self.assertEqual(authoring_response(prompt(review))['review']['Status'], 'PASS')
        for field, changed in (('Ref', 'other'), ('SnapshotHash', 'other'), ('Required', False), ('Available', False)):
            forged = copy.deepcopy(review)
            forged['specification']['Resources'][0][field] = changed
            with self.subTest(field=field):
                self.assertEqual(authoring_response(prompt(forged))['review']['Status'], 'FAIL')
        review.pop('expectedResources')
        review['resources'] = [{'Ref': 'file', 'ContentHash': 'snapshot'}]
        review['specification']['Resources'][0]['ID'] = 'authoring-resource:000001'
        self.assertEqual(authoring_response(prompt(review))['review']['Status'], 'PASS')
        review['specification']['Resources'][0]['SnapshotHash'] = 'changed'
        self.assertEqual(authoring_response(prompt(review))['review']['Status'], 'FAIL')

    def test_review_requires_sealed_resources_and_nonempty_declaration(self):
        value = self.candidate()
        value['profiles'] = [self.profile()]
        review = self.canonical_review_fixture(value)
        for declaration in ('', '   ', None):
            forged = copy.deepcopy(review)
            forged['specification']['Verifications'][0]['Declaration'] = declaration
            with self.subTest(declaration=declaration):
                self.assertEqual(authoring_response(prompt(forged))['review']['Status'], 'UNKNOWN')
        review.pop('expectedResources')
        with self.assertRaises(AuthoringMockError):
            authoring_response(prompt(review))

    def test_review_accepts_grouping_without_replacing_obligation_text(self):
        value = self.candidate()
        value['profiles'] = [self.profile()]
        value['candidateAcceptance'].append({'CandidateItemRef': 'derived-dod:user:2', 'Text': '另一条独立原文'})
        review = self.canonical_review_fixture(value)
        requirements = review['specification']['Requirements']
        grouped = requirements[1]
        grouped['SourceItemRefs'].append('derived-dod:user:2')
        grouped['Text'] = '同来源的分组说明，不是任何一条义务原文'
        requirements.pop()
        review['specification']['Obligations'][-1]['RequirementID'] = grouped['ID']
        for kind in mock.KINDS:
            review['kind'] = kind
            with self.subTest(kind=kind):
                self.assertEqual(authoring_response(prompt(review))['review']['Status'], 'PASS')

    def test_invalid_contract_fails_closed(self):
        candidate = self.candidate()
        duplicate = copy.deepcopy(candidate)
        duplicate['candidateAcceptance'].append(copy.deepcopy(duplicate['candidateAcceptance'][0]))
        for value in ({}, {**candidate, 'candidateAcceptance': []}, {**candidate, 'kind': 'invented'},
                      {**candidate, 'candidateAcceptance': [None]}, duplicate):
            with self.subTest(value=value), self.assertRaises(AuthoringMockError):
                authoring_response(prompt(value))


if __name__ == '__main__':
    unittest.main()
