from dataclasses import dataclass


@dataclass
class RepetitionDetectionParams:
    max_pattern_size: int
    min_pattern_size: int
    min_count: int


@dataclass
class SamplingParams:
    temperature: float
    max_tokens: int
    stop_token_ids: list
    ignore_eos: bool
    detokenize: bool
    repetition_detection: RepetitionDetectionParams
    extra_args: dict | None = None
