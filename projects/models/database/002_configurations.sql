CREATE TABLE configurations (
    key TEXT PRIMARY KEY,
    model TEXT NOT NULL,
    revision TEXT NOT NULL,
    name TEXT NOT NULL,
    settings TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 0,
    tested INTEGER NOT NULL DEFAULT 0,
    UNIQUE(model, revision, name)
);
CREATE UNIQUE INDEX gateway_selection ON configurations(model) WHERE enabled = 1;
CREATE TABLE follows (
    model TEXT NOT NULL,
    branch TEXT NOT NULL,
    revision TEXT NOT NULL,
    PRIMARY KEY(model, branch)
);
CREATE TABLE offline (
    model TEXT NOT NULL,
    revision TEXT NOT NULL,
    PRIMARY KEY(model, revision)
);

-- Preserve the actual arguments of existing 0.1 configurations. The old
-- profiles are only read here, once, when upgrading an existing installation.
INSERT INTO configurations(key,model,revision,name,settings,enabled,tested)
SELECT id,id,commit_hash,'Default',
    json_set(json_remove(settings,'$.profile'),
        '$.key',id,'$.name','Default','$.engine','vLLM','$.devices','0',
        '$.arguments',CASE json_extract(settings,'$.profile')
            WHEN 'Spark 35B' THEN '--trust-remote-code
--kv-cache-dtype=fp8
--attention-backend=flashinfer
--moe-backend=marlin
--max-num-seqs=8
--max-num-batched-tokens=8192
--enable-chunked-prefill
--async-scheduling
--enable-prefix-caching
--load-format=fastsafetensors
--enable-auto-tool-choice
--tool-call-parser=qwen3_xml
--reasoning-parser=qwen3
--language-model-only'
            WHEN 'Spark Flash' THEN '--tensor-parallel-size=1
--pipeline-parallel-size=1
--dtype=bfloat16
--kv-cache-dtype=fp8
--block-size=16
--load-format=b12x
--max-num-seqs=8
--max-num-batched-tokens=4096
--enable-chunked-prefill
--enable-prefix-caching
--mamba-cache-mode=align
--speculative-config={"method":"mtp","num_speculative_tokens":4}
--gdn-decode-kernel=b12x
--linear-backend=b12x
--moe-backend=b12x
--no-enable-flashinfer-autotune
--mm-encoder-tp-mode=data
--reasoning-parser=qwen3
--tool-call-parser=qwen3_xml
--enable-auto-tool-choice
--compilation-config={"pass_config":{"fuse_act_quant":true}}'
            ELSE '' END,
        '$.environment',CASE WHEN json_extract(settings,'$.profile')='Spark Flash'
            THEN 'PYTORCH_CUDA_ALLOC_CONF=expandable_segments:True
VLLM_PLE_TABLE_MEMORY=disk
B12X_DISK_BACKEND=io_uring
CUTE_DSL_ARCH=sm_121a
SAFETENSORS_FAST_GPU=1
VLLM_WORKER_MULTIPROC_METHOD=spawn
VLLM_SSM_CONV_STATE_LAYOUT=DS
VLLM_USE_AOT_COMPILE=1
VLLM_USE_MEGA_AOT_ARTIFACT=1
VLLM_USE_V2_MODEL_RUNNER=1
B12X_POLICY_MODE=auto
VLLM_MXFP8_LM_HEAD=1
VLLM_B12X_MOE_FP4_LAYER_MAX_INPUT_SCALE=w13
VLLM_B12X_MOE_FP4_FORCE_A16=1
B12X_W4A16_A4_PREFILL=1' ELSE '' END,
        '$.unconfined',json(CASE WHEN json_extract(settings,'$.profile')='Spark Flash' THEN 'true' ELSE 'false' END),
        '$.hostIPC',json('true')),
    enabled,prepared FROM models;
INSERT INTO follows(model,branch,revision)
SELECT id,json_extract(settings,'$.revision'),commit_hash FROM models
WHERE length(json_extract(settings,'$.revision'))<>40;
DROP TABLE models;
